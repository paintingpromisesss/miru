package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGeneratedNikkiRejectsStaleManagedState(t *testing.T) {
	old := []byte("nikki-rules: [\"DOMAIN,test.invalid,DIRECT\"]\nnikki-proxy-groups: [{name: A, type: select, proxies: [DIRECT], filter: old}]\nrule-providers: {a: {type: file, path: a.mrs}}\nproxy-providers: {p: {type: file, path: p.yaml}}")
	next := []byte("nikki-rules: []\nnikki-proxy-groups: [{name: A, type: select, proxies: [DIRECT]}]\nrule-providers: {a: {type: file, path: b.mrs}}")
	expected := "rules: [\"MATCH,DIRECT\"]\nproxy-groups: [{name: A, type: select, proxies: [DIRECT]}]\nrule-providers: {a: {type: file, path: b.mrs}}\n"
	before, _ := parseRoutingView(old, "nikki")
	after, _ := parseRoutingView(next, "nikki")
	for _, tc := range []struct {
		name, cfg string
		ok        bool
	}{
		{"exact", expected, true}, {"old last rule", "rules: [\"DOMAIN,test.invalid,DIRECT\",\"MATCH,DIRECT\"]\nproxy-groups: [{name: A,type: select, proxies: [DIRECT]}]\nrule-providers: {a: {type: file,path: b.mrs}}", false}, {"old field", "rules: []\nproxy-groups: [{name: A, type: select, proxies: [DIRECT], filter: old}]\nrule-providers: {a: {type: file, path: b.mrs}}", false}, {"stale rule provider", "rules: []\nproxy-groups: [{name: A, type: select, proxies: [DIRECT]}]\nrule-providers: {a: {type: file, path: a.mrs}}", false}, {"lingering proxy provider", expected + "proxy-providers: {p: {type: file, path: p.yaml}}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := parseRoutingView([]byte(tc.cfg), "standalone")
			if e != nil {
				t.Fatal(e)
			}
			if ok := generatedMatches(before, after, got, nil); ok != tc.ok {
				t.Fatalf("got %v want %v", ok, tc.ok)
			}
		})
	}
}
func TestActiveLastRuleDeletionChecksController(t *testing.T) {
	before, _ := parseRoutingView([]byte("rules: [\"DOMAIN,test.invalid,DIRECT\"]"), "standalone")
	after, _ := parseRoutingView([]byte("rules: []"), "standalone")
	live := []map[string]string{{"type": "Domain", "payload": "test.invalid", "proxy": "DIRECT"}}
	ctl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rules" {
			t.Error(r.URL.Path)
		}
		json.NewEncoder(w).Encode(map[string]any{"rules": live})
	}))
	defer ctl.Close()
	s := New(Config{MihomoAPI: ctl.URL})
	if s.activeMatches(context.Background(), before, after, after, false) {
		t.Fatal("old rule passed")
	}
	live = nil
	live = []map[string]string{}
	if !s.activeMatches(context.Background(), before, after, after, false) {
		t.Fatal("confirmed empty table was rejected")
	}
}
func TestNikkiFirewallRequiresEnabledJumps(t *testing.T) {
	ex, e := valuesToNft([]byte(`["1","0","1","1","0","redirect","tproxy"]`))
	if e != nil {
		t.Fatal(e)
	}
	objects := []map[string]any{{"table": map[string]string{"family": "inet", "name": "nikki"}}}
	for name, hook := range ex.hooks {
		objects = append(objects, map[string]any{"chain": map[string]string{"family": "inet", "table": "nikki", "name": name, "hook": hook}})
	}
	for source, names := range ex.jumps {
		for _, name := range names {
			objects = append(objects, map[string]any{"chain": map[string]string{"family": "inet", "table": "nikki", "name": name}}, map[string]any{"rule": map[string]any{"family": "inet", "table": "nikki", "chain": source, "expr": []any{map[string]any{"jump": map[string]any{"target": name}}}}})
		}
	}
	raw, _ := json.Marshal(map[string]any{"nftables": objects})
	if !ex.matches(raw) {
		t.Fatal("valid fixture rejected")
	}
	raw, _ = json.Marshal(map[string]any{"nftables": objects[:len(objects)-1]})
	if ex.matches(raw) {
		t.Fatal("missing jump accepted")
	}
	off, _ := valuesToNft([]byte(`["0",null,null,null,null,null,null]`))
	if !off.ready(context.Background()) {
		t.Fatal("disabled proxy must not execute nft")
	}
}
