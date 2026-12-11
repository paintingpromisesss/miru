package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Read only the fields needed to decide which hooks must have been installed.
// Upstream: nikki/files/ucode/hijack.ut at 9fa518b7a188081855ee070eb9c1cb0dca59ccb7.
const nikkiProxySettings = `import { cursor } from 'uci';
const c = cursor(); if (!c.load('nikki')) exit(1);
const p = c.get_all('nikki','proxy'); if (!p) exit(1);
printf('%J',[p.enabled,p.router_proxy,p.lan_proxy,p.ipv4_dns_hijack,p.ipv6_dns_hijack,p.tcp_mode,p.udp_mode]);`

type boundedCommandOutput struct {
	bytes.Buffer
	left int
}

func (w *boundedCommandOutput) Write(p []byte) (int, error) {
	if len(p) > w.left {
		return 0, errors.New("output exceeds limit")
	}
	w.left -= len(p)
	return w.Buffer.Write(p)
}
func commandRead(ctx context.Context, max int, name string, args ...string) ([]byte, error) {
	probe, stop := context.WithTimeout(ctx, 2*time.Second)
	defer stop()
	cmd := exec.CommandContext(probe, name, args...)
	cmd.WaitDelay = 200 * time.Millisecond
	w := &boundedCommandOutput{left: max}
	cmd.Stdout = w
	if err := cmd.Run(); err != nil {
		return nil, errors.New("command did not supply readiness evidence")
	}
	return w.Bytes(), nil
}

type nftExpect struct {
	enabled bool
	hooks   map[string]string
	jumps   map[string][]string
}

func valuesToNft(raw []byte) (nftExpect, error) {
	var a []*string
	if json.Unmarshal(raw, &a) != nil || len(a) != 7 {
		return nftExpect{}, errors.New("invalid Nikki transparent proxy settings")
	}
	b := make([]bool, 5)
	for i := range b {
		if a[i] == nil {
			continue
		}
		switch strings.ToLower(*a[i]) {
		case "1", "on", "yes", "true", "enabled":
			b[i] = true
		case "0", "off", "no", "false", "disabled":
		default:
			return nftExpect{}, errors.New("invalid Nikki transparent proxy setting")
		}
	}
	ex := nftExpect{enabled: b[0], hooks: map[string]string{}, jumps: map[string][]string{}}
	if !ex.enabled {
		return ex, nil
	}
	tcp, udp := "", ""
	if a[5] != nil {
		tcp = *a[5]
	}
	if a[6] != nil {
		udp = *a[6]
	}
	if !(tcp == "" || tcp == "redirect" || tcp == "tproxy" || tcp == "tun") || !(udp == "" || udp == "tproxy" || udp == "tun") {
		return ex, errors.New("unknown Nikki transparent proxy mode")
	}
	for _, side := range []struct {
		on                      bool
		name, nat, mangle, hook string
	}{{b[1], "router", "nat_output", "mangle_output", "output"}, {b[2], "lan", "dstnat", "mangle_prerouting_lan", "prerouting"}} {
		if !side.on {
			continue
		}
		ex.hooks[side.nat] = side.hook
		ex.hooks[side.mangle] = side.hook
		if side.name == "router" {
			ex.hooks["mangle_prerouting_router"] = "prerouting"
		}
		if b[3] || b[4] {
			ex.jumps[side.nat] = append(ex.jumps[side.nat], side.name+"_dns_hijack")
		}
		if tcp == "redirect" {
			ex.jumps[side.nat] = append(ex.jumps[side.nat], side.name+"_redirect")
		}
		for _, kind := range []string{"tproxy", "tun"} {
			if tcp == kind || udp == kind {
				ex.jumps[side.mangle] = append(ex.jumps[side.mangle], side.name+"_"+kind)
			}
		}
	}
	return ex, nil
}
func collectJumps(value any, found map[string]bool) {
	switch v := value.(type) {
	case []any:
		for _, x := range v {
			collectJumps(x, found)
		}
	case map[string]any:
		for k, x := range v {
			if k == "jump" {
				if dst, ok := x.(map[string]any); ok {
					if target, ok := dst["target"].(string); ok {
						found[target] = true
					}
				}
			}
			collectJumps(x, found)
		}
	}
}
func (ex nftExpect) matches(raw []byte) bool {
	if !ex.enabled {
		return true
	}
	type object struct {
		Family, Table, Name, Chain, Hook string
		Expr                             []any
	}
	var report struct {
		NFTables []struct{ Table, Chain, Rule *object }
	}
	if json.Unmarshal(raw, &report) != nil {
		return false
	}
	table := false
	chains := map[string]string{}
	rules := map[string]map[string]bool{}
	for _, obj := range report.NFTables {
		if t := obj.Table; t != nil && t.Family == "inet" && t.Name == "nikki" {
			table = true
		}
		if c := obj.Chain; c != nil && c.Family == "inet" && c.Table == "nikki" {
			chains[c.Name] = c.Hook
		}
		if r := obj.Rule; r != nil && r.Family == "inet" && r.Table == "nikki" {
			if rules[r.Chain] == nil {
				rules[r.Chain] = map[string]bool{}
			}
			collectJumps(r.Expr, rules[r.Chain])
		}
	}
	if !table {
		return false
	}
	for c, hook := range ex.hooks {
		if chains[c] != hook {
			return false
		}
	}
	for c, targets := range ex.jumps {
		for _, target := range targets {
			if _, exist := chains[target]; !exist || !rules[c][target] {
				return false
			}
		}
	}
	return true
}
func readNftExpectation(ctx context.Context) (nftExpect, error) {
	raw, e := commandRead(ctx, 2048, "ucode", "-e", nikkiProxySettings)
	if e != nil {
		return nftExpect{}, fmt.Errorf("Nikki: cannot read transparent proxy UCI settings")
	}
	return valuesToNft(raw)
}
func (ex nftExpect) ready(ctx context.Context) bool {
	if !ex.enabled {
		return true
	}
	// Terse output omits set elements (the country sets can be very large).
	raw, e := commandRead(ctx, 2<<20, "nft", "--terse", "--json", "list", "table", "inet", "nikki")
	return e == nil && ex.matches(raw)
}
