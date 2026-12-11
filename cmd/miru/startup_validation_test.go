package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStartupInputsRejectInvalidAndResolveAuto(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name, data, proxy string
		relative, ok      bool
	}{
		{"mapping", "{}", "none", false, true},
		{"relative", "{}", "none", true, false},
		{"list", "[a,b]", "none", false, false},
		{"empty", "", "none", false, false},
		{"second-doc", "{}\n---\n[]", "none", false, false},
		{"auto", "mixed-port: 7777", "auto", false, true},
		{"bad-inbound", "mixed-port: not-a-port", "auto", false, false},
		{"bad-proxy", "{}", "http://127.0.0.1:7777/path", false, false},
		{"secret-redaction", "{}", "ftp://tkn:sensitive@localhost:80", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(dir, tc.name)
			if e := os.WriteFile(p, []byte(tc.data), 0600); e != nil {
				t.Fatal(e)
			}
			if tc.relative {
				p = "./" + tc.name
			}
			_, proxy, e := loadStartupConfig("standalone", p, "", tc.proxy)
			if tc.ok != (e == nil) {
				t.Fatalf("err=%v", e)
			}
			if tc.name == "auto" && proxy != "http://127.0.0.1:7777" {
				t.Fatalf("proxy %q", proxy)
			}
		})
	}
}

func TestInvalidInputRejectedByBothEntrypoints(t *testing.T) {
	if marker := os.Getenv("MIRU_TEST_ENTRYPOINT"); marker != "" {
		os.Args = os.Args[:1]
		if marker == "check" {
			os.Args = append(os.Args, "-check-config")
		}
		main()
		return
	}
	root := t.TempDir()
	cfg := filepath.Join(root, "c.yaml")
	if err := os.WriteFile(cfg, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, which := range []string{"check", "serve"} {
		for _, tc := range []struct{ name, value, want string }{{"MIRU_CONFIG", "./relative", "must be absolute"}, {"MIRU_GITHUB_PROXY", "ftp://fixture@127.0.0.1:99", "invalid catalog proxy URL"}, {"MIRU_PORT", "65536", "admin port"}, {"MIRU_BIND", "localhost", "admin bind"}} {
			cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestInvalidInputRejectedByBothEntrypoints$")
			cmd.Env = append(os.Environ(), "MIRU_TEST_ENTRYPOINT="+which, "MIRU_MODE=standalone", "MIRU_CONFIG="+cfg, "MIRU_RULES_DIR="+filepath.Join(root, "cache"), "MIRU_GITHUB_PROXY=none", "MIRU_MIHOMO_API=auto", "MIRU_BIND=127.0.0.1", "MIRU_PORT=8787", "MIRU_NO_AUTH=1", "MIRU_PASSWORD=", "MIRU_ADMIN_ORIGIN=", "MIRU_ALLOW_INSECURE_HTTP=false", tc.name+"="+tc.value)
			out, e := cmd.CombinedOutput()
			if e == nil || !strings.Contains(string(out), tc.want) || strings.Contains(string(out), "fixture@") {
				t.Fatalf("%s %s: %v: %s", which, tc.name, e, out)
			}
		}
	}
	if _, e := os.Stat(filepath.Join(root, "cache")); !os.IsNotExist(e) {
		t.Fatal("validation touched cache")
	}
}
