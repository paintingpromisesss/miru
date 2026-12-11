package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"miru/internal/config"
)

func TestNikkiDiscoveryTracksRuntimeGenerations(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mixin.yaml")
	runtime := filepath.Join(dir, "run.yaml")
	if e := os.WriteFile(path, []byte("{}\n"), 0600); e != nil {
		t.Fatal(e)
	}
	ed, e := config.NewModeEditor(path, "nikki")
	if e != nil {
		t.Fatal(e)
	}
	s := New(Config{Editor: ed, Mode: "nikki", ConfigPath: path, EffectivePath: runtime})
	for _, token := range []string{"fixture-one", "fixture-two", ""} {
		ctl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			expected := ""
			if token != "" {
				expected = "Bearer " + token
			}
			if r.Header.Get("Authorization") != expected || r.URL.Path != "/version" {
				w.WriteHeader(401)
				return
			}
			w.Write([]byte(`{"version":"fixture"}`))
		}))
		defer ctl.Close()
		addr := strings.TrimPrefix(ctl.URL, "http://")
		if e := config.AtomicBytes(runtime, []byte("external-controller: "+addr+"\nsecret: '"+token+"'\n")); e != nil {
			t.Fatal(e)
		}
		got := s.CheckMihomo(context.Background())
		if !got.Alive || got.Version != "fixture" || got.API != ctl.URL {
			t.Fatalf("generation not detected correctly: %+v", got)
		}
	}
}

func TestRuleProjectionForQUICAndIPv6(t *testing.T) {
	for _, tc := range []struct{ rule, kind, payload, proxy string }{
		{"AND,((NETWORK,udp),(DST-PORT,443),(RULE-SET,Shared)),REJECT", "AND", "((Network,udp) && (DstPort,443) && (RuleSet,Shared))", "REJECT"},
		{"IP-CIDR6,2001:db8::/32,DIRECT,no-resolve", "IPCIDR", "2001:db8::/32", "DIRECT"},
		{"MATCH,DIRECT", "Match", "", "DIRECT"},
	} {
		if !matchesRule(tc.rule, coreRule{Type: tc.kind, Payload: tc.payload, Proxy: tc.proxy}) {
			t.Errorf("%s did not match", tc.rule)
		}
	}
}
