package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"miru/internal/config"
)

// No service outside this temp directory is run. Native restart is replaced;
// the config/credentials, controller HTTP probe and nftables JSON path are real.
func TestNikkiRestartChecksCurrentRevisionAndFirewall(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		staleRoutes, firewallMissing bool
		want                         string
	}{{"verified", false, false, ""}, {"stale last managed rule", true, false, "generated routing"}, {"missing firewall", false, true, "nftables"}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			source := filepath.Join(dir, "mixin")
			run := filepath.Join(dir, "effective")
			old := []byte("nikki-rules: [\"DOMAIN,test.invalid,DIRECT\"]\n")
			candidate := []byte("nikki-rules: []\n")
			if e := config.AtomicBytes(source, candidate); e != nil {
				t.Fatal(e)
			}
			ctl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer current-fixture" {
					w.WriteHeader(401)
					return
				}
				switch r.URL.Path {
				case "/version":
					w.Write([]byte(`{"version":"fixture"}`))
				case "/rules":
					json.NewEncoder(w).Encode(map[string]any{"rules": []coreRule{{Type: "Match", Proxy: "DIRECT"}}})
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer ctl.Close()
			initial := []byte("secret: previous-fixture\nexternal-controller: 127.0.0.1:1\nrules: [\"DOMAIN,test.invalid,DIRECT\",\"MATCH,DIRECT\"]\n")
			if e := config.AtomicBytes(run, initial); e != nil {
				t.Fatal(e)
			}
			if e := os.WriteFile(filepath.Join(dir, "ucode"), []byte("#!/bin/sh\nprintf '%s' '[\"1\",\"0\",\"1\",\"0\",\"0\",\"redirect\",\"\"]'\n"), 0700); e != nil {
				t.Fatal(e)
			}
			nft := `{"nftables":[{"table":{"family":"inet","name":"nikki"}},{"chain":{"family":"inet","table":"nikki","name":"dstnat","hook":"prerouting"}},{"chain":{"family":"inet","table":"nikki","name":"mangle_prerouting_lan","hook":"prerouting"}},{"chain":{"family":"inet","table":"nikki","name":"lan_redirect"}},{"rule":{"family":"inet","table":"nikki","chain":"dstnat","expr":[{"jump":{"target":"lan_redirect"}}]}}]}`
			if tc.firewallMissing {
				nft = `{"nftables":[]}`
			}
			if e := os.WriteFile(filepath.Join(dir, "nft"), []byte("#!/bin/sh\n[ \"$*\" = '--terse --json list table inet nikki' ] || exit 2\nprintf '%s' '"+nft+"'\n"), 0700); e != nil {
				t.Fatal(e)
			}
			t.Setenv("PATH", dir)
			ed, e := config.NewModeEditor(source, "nikki")
			if e != nil {
				t.Fatal(e)
			}
			s := New(Config{Editor: ed, Mode: "nikki", ConfigPath: source, EffectivePath: run})
			attempts := 0
			s.restartService = func(context.Context) error {
				attempts++
				rows := "\"MATCH,DIRECT\""
				if tc.staleRoutes {
					rows = "\"DOMAIN,test.invalid,DIRECT\"," + rows
				}
				return config.AtomicBytes(run, []byte("secret: current-fixture\nexternal-controller: "+strings.TrimPrefix(ctl.URL, "http://")+"\nrules: ["+rows+"]\n"))
			}
			ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
			defer cancel()
			e = s.applyRevision(ctx, nil, old, candidate)
			if attempts != 1 || tc.want == "" && e != nil || tc.want != "" && (e == nil || !strings.Contains(e.Error(), tc.want)) {
				t.Fatalf("restart=%d, error=%v", attempts, e)
			}
		})
	}
}
