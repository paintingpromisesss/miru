package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckConfig(t *testing.T) {
	if os.Getenv("MIRU_TEST_CHECK_CONFIG") == "1" {
		os.Args = append(os.Args[:1], "-check-config")
		main()
		return
	}
	dir := t.TempDir()
	config := filepath.Join(dir, "config.yaml")
	cache := filepath.Join(dir, "not-created")
	if err := os.WriteFile(config, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, password, bind, noAuth, insecure, want string
		ok                                           bool
	}{
		{"password loopback", "fixture", "127.0.0.1", "false", "false", "Configuration OK", true},
		{"missing password loopback", "", "127.0.0.1", "false", "false", "set MIRU_PASSWORD", false},
		{"passwordless loopback", "", "127.0.0.1", "true", "false", "Configuration OK", true},
		{"passwordless LAN", "", "192.0.2.10", "true", "false", "Configuration OK", true},
		{"legacy authenticated LAN", "fixture", "192.0.2.10", "false", "false", "Configuration OK", true},
		{"loopback cleartext opt-in", "fixture", "127.0.0.1", "false", "true", "do not set MIRU_ALLOW_INSECURE_HTTP", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestCheckConfig$")
			cmd.Env = append(os.Environ(), "MIRU_TEST_CHECK_CONFIG=1", "MIRU_MODE=standalone", "MIRU_CONFIG="+config,
				"MIRU_RULES_DIR="+cache, "MIRU_PASSWORD="+tc.password, "MIRU_BIND="+tc.bind, "MIRU_PORT=8787",
				"MIRU_NO_AUTH="+tc.noAuth, "MIRU_ALLOW_INSECURE_HTTP="+tc.insecure, "MIRU_ADMIN_ORIGIN=")
			out, err := cmd.CombinedOutput()
			if tc.ok && (err != nil || !strings.Contains(string(out), tc.want)) {
				t.Fatalf("preflight failed: %v, %s", err, out)
			}
			if !tc.ok && (err == nil || !strings.Contains(string(out), tc.want)) {
				t.Fatalf("preflight did not reject access settings: %v, %s", err, out)
			}
			if _, err := os.Stat(cache); !os.IsNotExist(err) {
				t.Fatalf("preflight touched cache directory: %v", err)
			}
		})
	}
}
