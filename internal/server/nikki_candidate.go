package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const nikkiProfileLimit = 12 << 20

// Separate UCI lookup from generation so the selected base and package toggles
// can be checked before invoking the installed generator.
const nikkiProfileInputsQuery = `
import { cursor } from 'uci';
const c = cursor();
if (!c.load('nikki')) exit(1);
const app = c.get_all('nikki', 'config');
const mixin = c.get_all('nikki', 'mixin');
const proxy = c.get_all('nikki', 'proxy');
if (!app || !mixin) exit(1);
const flags = {};
for (let key in ['authentication', 'tun_dns_hijack', 'fake_ip_filter', 'hosts',
 'dns_nameserver', 'dns_nameserver_policy', 'sniffer_force_domain_name',
 'sniffer_ignore_domain_name', 'sniffer_sniff']) {
 flags[key] = mixin[key] ?? '0';
}
printf('%J', {
 profile: app.profile, core_only: app.core_only ?? '0',
 file_mixin: mixin.mixin_file_content ?? '0', generate_rules: mixin.rule ?? '0',
 network_proxy: proxy?.enabled ?? '0', overwrite: flags
});
`

type nikkiProfileInputs struct {
	Profile       string            `json:"profile"`
	CoreOnly      string            `json:"core_only"`
	FileMixin     string            `json:"file_mixin"`
	GenerateRules string            `json:"generate_rules"`
	NetworkProxy  string            `json:"network_proxy"`
	Overwrite     map[string]string `json:"overwrite"`
}

type nikkiCandidate struct{ previous, next []byte }

func (s *Server) nikkiRuntimeCandidate(ctx context.Context, before, after []byte) (nikkiCandidate, error) {
	if s.effectivePath == "" {
		return nikkiCandidate{}, errors.New("Nikki effective profile path is unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	home := filepath.Dir(filepath.Dir(s.effectivePath))
	data, err := nikkiCommand(ctx, "ucode", "-e", nikkiProfileInputsQuery)
	if err != nil {
		return nikkiCandidate{}, errors.New("Cannot read selected Nikki profile settings")
	}
	var input nikkiProfileInputs
	if json.Unmarshal(data, &input) != nil {
		return nikkiCandidate{}, errors.New("Invalid Nikki profile settings")
	}
	basePath, err := input.selectedPath(home)
	if err != nil {
		return nikkiCandidate{}, err
	}
	base, err := readNikkiProfile(basePath)
	if err != nil {
		return nikkiCandidate{}, errors.New("Selected Nikki profile or cached subscription is unavailable")
	}
	active, err := readNikkiProfile(s.effectivePath)
	if err != nil {
		return nikkiCandidate{}, errors.New("Cannot read effective Nikki profile")
	}
	generated, err := nikkiCommand(ctx, "ucode", "-S", filepath.Join(home, "ucode", "mixin.uc"))
	if err != nil {
		return nikkiCandidate{}, errors.New("Nikki UCI mixin generation failed")
	}
	if !json.Valid(generated) {
		return nikkiCandidate{}, errors.New("Invalid Nikki UCI mixin output")
	}
	return buildNikkiCandidate(ctx, input, base, before, after, generated, active, filepath.Dir(s.effectivePath), "yq", "/usr/bin/mihomo")
}

func (in nikkiProfileInputs) selectedPath(home string) (string, error) {
	if in.CoreOnly != "0" || in.FileMixin != "1" || in.GenerateRules != "0" || (in.NetworkProxy != "0" && in.NetworkProxy != "1") {
		return "", errors.New("Nikki profile settings are incompatible with profile generation")
	}
	kind, name, ok := strings.Cut(in.Profile, ":")
	if !ok || name == "" || name == "." || name == ".." || !filepath.IsLocal(name) || strings.ContainsAny(name, ":/\\\x00\r\n") {
		return "", errors.New("Invalid local Nikki profile selection")
	}
	switch kind {
	case "file":
		return filepath.Join(home, "profiles", name), nil
	case "subscription":
		return filepath.Join(home, "subscriptions", name+".yaml"), nil
	default:
		return "", errors.New("Unsupported Nikki profile selection")
	}
}

func readNikkiProfile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > nikkiProfileLimit {
		return nil, errors.New("Invalid profile file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, nikkiProfileLimit+1))
	if err != nil || len(data) > nikkiProfileLimit {
		return nil, errors.New("Cannot read a complete bounded profile")
	}
	return data, nil
}

type limitedProfileOutput struct{ bytes.Buffer }

func (o *limitedProfileOutput) Write(p []byte) (int, error) {
	if o.Len()+len(p) > nikkiProfileLimit {
		return 0, errors.New("Profile command output too large")
	}
	return o.Buffer.Write(p)
}

func nikkiCommand(ctx context.Context, executable string, args ...string) ([]byte, error) {
	var output limitedProfileOutput
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Stdout = &output
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

var nikkiOverwrittenPaths = []struct {
	flag  string
	paths []string
}{
	{"authentication", []string{".authentication"}},
	{"tun_dns_hijack", []string{".tun.dns-hijack"}},
	{"fake_ip_filter", []string{".dns.fake-ip-filter"}},
	{"hosts", []string{".hosts"}},
	{"dns_nameserver", []string{".dns.default-nameserver", ".dns.proxy-server-nameserver", ".dns.direct-nameserver", ".dns.nameserver", ".dns.fallback"}},
	{"dns_nameserver_policy", []string{".dns.nameserver-policy"}},
	{"sniffer_force_domain_name", []string{".sniffer.force-domain"}},
	{"sniffer_ignore_domain_name", []string{".sniffer.skip-domain"}},
	{"sniffer_sniff", []string{".sniffer.sniff"}},
}

const nikkiTunFields = `.auto-route = false | .auto-redirect = false | .auto-detect-interface = false | .disable-icmp-forwarding = true`

func buildNikkiCandidate(ctx context.Context, input nikkiProfileInputs, base, before, after, generated, active []byte, runDir, yq, core string) (nikkiCandidate, error) {
	temp, err := os.MkdirTemp(runDir, ".miru-nikki-candidate-")
	if err != nil {
		return nikkiCandidate{}, errors.New("Cannot prepare private Nikki candidate")
	}
	defer os.RemoveAll(temp)
	put := func(name string, data []byte) (string, error) {
		if len(data) > nikkiProfileLimit {
			return "", errors.New("Nikki profile input too large")
		}
		path := filepath.Join(temp, name)
		if err := os.WriteFile(path, data, 0600); err != nil {
			return "", errors.New("Cannot write private Nikki candidate input")
		}
		return path, nil
	}
	basePath, err := put("base.yaml", base)
	if err != nil {
		return nikkiCandidate{}, err
	}
	genPath, err := put("uci.yaml", generated)
	if err != nil {
		return nikkiCandidate{}, err
	}
	for _, rule := range nikkiOverwrittenPaths {
		switch input.Overwrite[rule.flag] {
		case "0", "":
		case "1":
			parts := make([]string, 0, len(rule.paths))
			for _, p := range rule.paths {
				parts = append(parts, "del("+p+")")
			}
			if _, err := nikkiCommand(ctx, yq, "-M", "-i", strings.Join(parts, " | "), basePath); err != nil {
				return nikkiCandidate{}, errors.New("Nikki base overwrite failed")
			}
		default:
			return nikkiCandidate{}, errors.New("Invalid Nikki overwrite setting: " + rule.flag)
		}
	}
	mergeExpression := `... comments="" | . as $profile ireduce ({}; . * $profile)`
	for _, section := range []string{"proxies", "proxy-groups", "rules"} {
		mergeExpression += fmt.Sprintf(" | .%s = .nikki-%s + .%s | del(.nikki-%s)", section, section, section, section)
	}
	mergeExpression += " | explode(.)"
	render := func(mixin []byte) ([]byte, error) {
		mixPath, err := put("mixin.yaml", mixin)
		if err != nil {
			return nil, err
		}
		merged, err := nikkiCommand(ctx, yq, "-M", "eval-all", mergeExpression, basePath, mixPath, genPath)
		if err != nil {
			return nil, errors.New("Nikki profile merge failed")
		}
		if input.NetworkProxy == "1" {
			mergedPath, err := put("merged.yaml", merged)
			if err != nil {
				return nil, err
			}
			// Check presence without accidentally creating a TUN block that Nikki would leave absent.
			for _, section := range []struct{ key, expr string }{
				{"tun", ".tun |= (" + nikkiTunFields + ")"},
				{"listeners", `(.listeners[] | select(.type == "tun")) |= (` + nikkiTunFields + ")"},
			} {
				present, err := nikkiCommand(ctx, yq, "-M", "eval", `has("`+section.key+`")`, mergedPath)
				if err != nil {
					return nil, errors.New("Cannot inspect Nikki managed listeners")
				}
				if strings.TrimSpace(string(present)) == "true" {
					if _, err := nikkiCommand(ctx, yq, "-M", "-i", section.expr, mergedPath); err != nil {
						return nil, errors.New("Cannot normalize Nikki managed listeners")
					}
				}
			}
			merged, err = readNikkiProfile(mergedPath)
			if err != nil {
				return nil, err
			}
		}
		return merged, nil
	}
	reproduced, err := render(before)
	if err != nil {
		return nikkiCandidate{}, err
	}
	if !equalNikkiProfiles(reproduced, active) {
		return nikkiCandidate{}, errors.New("Nikki inputs no longer reproduce the running profile")
	}
	next, err := render(after)
	if err != nil {
		return nikkiCandidate{}, err
	}
	candidatePath, err := put("candidate.yaml", next)
	if err != nil {
		return nikkiCandidate{}, err
	}
	if _, err := nikkiCommand(ctx, core, "-d", runDir, "-f", candidatePath, "-t"); err != nil {
		return nikkiCandidate{}, errors.New("Mihomo rejected the temporary Nikki profile")
	}
	return nikkiCandidate{previous: active, next: next}, nil
}

func parseNikkiProfile(data []byte) (map[string]any, error) {
	var profile map[string]any
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&profile); err != nil || profile == nil {
		return nil, errors.New("Nikki profile is not a YAML mapping")
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("Nikki profile has multiple YAML documents")
	}
	return profile, nil
}

func equalNikkiProfiles(a, b []byte) bool {
	first, aErr := parseNikkiProfile(a)
	second, bErr := parseNikkiProfile(b)
	return aErr == nil && bErr == nil && reflect.DeepEqual(first, second)
}
