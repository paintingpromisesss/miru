package server

import (
	"bytes"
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

func newRoutingGuardServer(t *testing.T, mode, source, runtime string) (*Server, *http.ServeMux, string, string, *int) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	rulesDir := filepath.Join(dir, "rules")
	if err := os.MkdirAll(rulesDir, 0700); err != nil {
		t.Fatal(err)
	}
	effectivePath := ""
	if runtime != "" {
		effectivePath = filepath.Join(dir, "runtime.yaml")
		if err := os.WriteFile(effectivePath, []byte(runtime), 0600); err != nil {
			t.Fatal(err)
		}
	}
	editor, err := config.NewModeEditor(path, mode)
	if err != nil {
		t.Fatal(err)
	}
	applies := 0
	s := New(Config{
		Editor: editor, ConfigPath: path, RulesDir: rulesDir,
		Mode: mode, EffectivePath: effectivePath,
		Apply: func() error { applies++; return nil },
	})
	mux := http.NewServeMux()
	registerCurrentClientRoutes(s, mux)
	return s, mux, path, rulesDir, &applies
}

func routingGuardRequest(t *testing.T, mux *http.ServeMux, method, path string, body any, want int) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, path, reader))
	if rec.Code != want {
		t.Fatalf("%s %s: %d, want %d: %s", method, path, rec.Code, want, rec.Body.String())
	}
	return rec
}

// rejectionBaseline freezes mtime so a rejected mutation that rewrites the
// file and then restores the bytes is still observable.
func rejectionBaseline(t *testing.T, path string) (os.FileInfo, []byte) {
	t.Helper()
	stamp := time.Unix(1_600_000_000, 0)
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return info, data
}

func assertRejectedWithoutWrite(t *testing.T, path string, before os.FileInfo, source []byte, applies int) {
	t.Helper()
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("rejected mutation wrote or replaced the configuration")
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(source, got) {
		t.Fatalf("rejected mutation changed bytes: %q %v", got, err)
	}
	if _, err := os.Stat(path + ".miru.bak"); !os.IsNotExist(err) {
		t.Fatalf("rejected mutation created a backup: %v", err)
	}
	if applies != 0 {
		t.Fatalf("rejected mutation applied %d times", applies)
	}
}

const routingGuardBase = `
proxy-groups:
  - name: GROUP-A
    type: select
    proxies: [DIRECT]
  - name: GROUP-B
    type: select
    proxies: [GROUP-A]
  - name: GROUP-USE
    type: select
    use: [sub]
proxy-providers:
  sub:
    type: http
    url: https://example.org/sub.yaml
    path: ./proxy_providers/sub.yaml
rule-providers:
  rules-a:
    type: http
    behavior: domain
    format: mrs
    url: https://example.org/a.mrs
    path: ./rules/a.mrs
rules:
  - RULE-SET,rules-a,GROUP-A
  - AND,((RULE-SET,rules-a),(NETWORK,udp)),GROUP-B
  - MATCH,DIRECT
`

func TestRoutingGuardRejectsReferencedGroupDelete(t *testing.T) {
	_, mux, path, _, applies := newRoutingGuardServer(t, "standalone", routingGuardBase, "")
	beforeInfo, before := rejectionBaseline(t, path)
	rec := routingGuardRequest(t, mux, http.MethodDelete, "/api/proxy-groups?name=GROUP-A", nil, http.StatusBadRequest)
	body := rec.Body.String()
	for _, want := range []string{"locations", "proxy-groups[0].proxies[0]", "rules[0]"} {
		if !strings.Contains(body, want) {
			t.Fatalf("response %q missing %q", body, want)
		}
	}
	assertRejectedWithoutWrite(t, path, beforeInfo, before, *applies)
}

func TestRoutingGuardRejectsProviderRenameWithGroupUse(t *testing.T) {
	_, mux, path, _, applies := newRoutingGuardServer(t, "standalone", routingGuardBase, "")
	beforeInfo, before := rejectionBaseline(t, path)
	rec := routingGuardRequest(t, mux, http.MethodPut, "/api/proxy-providers",
		map[string]any{"old_name": "sub", "name": "renamed"}, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "proxy-groups[2].use[0]") {
		t.Fatalf("missing blocking location: %s", rec.Body.String())
	}
	assertRejectedWithoutWrite(t, path, beforeInfo, before, *applies)
}

func TestRoutingGuardRejectsReferencedGroupRename(t *testing.T) {
	_, mux, path, _, applies := newRoutingGuardServer(t, "standalone", routingGuardBase, "")
	beforeInfo, before := rejectionBaseline(t, path)
	rec := routingGuardRequest(t, mux, http.MethodPut, "/api/proxy-groups",
		map[string]any{"old_name": "GROUP-A", "name": "GROUP-Z"}, http.StatusBadRequest)
	body := rec.Body.String()
	for _, want := range []string{"proxy-groups[1].proxies[0]", "rules[0]"} {
		if !strings.Contains(body, want) {
			t.Fatalf("response %q missing %q", body, want)
		}
	}
	assertRejectedWithoutWrite(t, path, beforeInfo, before, *applies)
}

func TestRoutingGuardAllowsProviderReuse(t *testing.T) {
	const source = `
proxy-groups:
  - name: PROXY
    type: select
    proxies: [DIRECT]
rule-providers:
  alpha:
    type: http
    behavior: domain
    format: mrs
    url: https://example.org/alpha.mrs
    path: ./rules/alpha.mrs
rules:
  - MATCH,DIRECT
`
	s, mux, _, _, applies := newRoutingGuardServer(t, "standalone", source, "")
	routingGuardRequest(t, mux, http.MethodPost, "/api/rules", map[string]any{
		"name": "alpha", "behavior": "domain", "format": "mrs",
		"url": "https://example.org/alpha.mrs", "proxy_group": "PROXY",
	}, http.StatusOK)
	if *applies != 1 {
		t.Fatalf("applies = %d", *applies)
	}
	if len(s.editor.GetRuleProviders()) != 1 {
		t.Fatalf("provider definitions = %d", len(s.editor.GetRuleProviders()))
	}
	if names := s.editor.GetRuleSetNames(); len(names) != 1 || names[0] != "alpha" {
		t.Fatalf("routes = %q", names)
	}
}

func TestRoutingGuardRejectsUnregisterLeavingNestedRuleSet(t *testing.T) {
	_, mux, path, rulesDir, applies := newRoutingGuardServer(t, "standalone", routingGuardBase, "")
	beforeInfo, before := rejectionBaseline(t, path)
	cache := filepath.Join(rulesDir, "a.mrs")
	if err := os.WriteFile(cache, []byte("cache"), 0600); err != nil {
		t.Fatal(err)
	}
	rec := routingGuardRequest(t, mux, http.MethodDelete, "/api/rules?name=rules-a&delete_file=true", nil, http.StatusBadRequest)
	body := rec.Body.String()
	for _, want := range []string{"rules-a", "rules[0]"} {
		if !strings.Contains(body, want) {
			t.Fatalf("response %q missing %q", body, want)
		}
	}
	assertRejectedWithoutWrite(t, path, beforeInfo, before, *applies)
	if b, err := os.ReadFile(cache); err != nil || string(b) != "cache" {
		t.Fatalf("rejected unregister touched cache: %q %v", b, err)
	}
}

func TestRoutingGuardRejectsOpaqueDependentUnregister(t *testing.T) {
	const source = `
proxy-groups:
  - name: PROXY
    type: select
    proxies: [DIRECT]
rule-providers:
  rules-a:
    type: http
    behavior: domain
    format: mrs
    url: https://example.org/a.mrs
    path: ./rules/a.mrs
rules:
  - RULE-SET,rules-a,PROXY
  - FUTURE-RULE,one,(two,three),PROXY,extra
  - MATCH,DIRECT
`
	_, mux, path, rulesDir, applies := newRoutingGuardServer(t, "standalone", source, "")
	beforeInfo, before := rejectionBaseline(t, path)
	cache := filepath.Join(rulesDir, "a.mrs")
	if err := os.WriteFile(cache, []byte("cache"), 0600); err != nil {
		t.Fatal(err)
	}
	rec := routingGuardRequest(t, mux, http.MethodDelete, "/api/rules?name=rules-a&delete_file=true", nil, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "unverifiable-reference") || !strings.Contains(rec.Body.String(), "rules[0]") {
		t.Fatalf("missing opaque diagnostic: %s", rec.Body.String())
	}
	assertRejectedWithoutWrite(t, path, beforeInfo, before, *applies)
	if _, err := os.Stat(cache); err != nil {
		t.Fatalf("rejected unregister touched cache: %v", err)
	}
}

func TestRoutingGuardAllowsSafeUnregister(t *testing.T) {
	const source = `
proxy-groups:
  - name: PROXY
    type: select
    proxies: [DIRECT]
rule-providers:
  rules-a:
    type: http
    behavior: domain
    format: mrs
    url: https://example.org/a.mrs
    path: ./rules/a.mrs
rules:
  - RULE-SET,rules-a,PROXY
  - MATCH,DIRECT
`
	s, mux, path, rulesDir, applies := newRoutingGuardServer(t, "standalone", source, "")
	cache := filepath.Join(rulesDir, "a.mrs")
	if err := os.WriteFile(cache, []byte("cache"), 0600); err != nil {
		t.Fatal(err)
	}
	routingGuardRequest(t, mux, http.MethodDelete, "/api/rules?name=rules-a&delete_file=true", nil, http.StatusOK)
	if *applies != 1 {
		t.Fatalf("safe unregister applies = %d", *applies)
	}
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatalf("safe unregister kept cache: %v", err)
	}
	if len(s.editor.GetRuleProviders()) != 0 || len(s.editor.GetRuleSetNames()) != 0 {
		t.Fatal("safe unregister left provider or route")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestRoutingGuardRejectsUnregisterWithInheritedReference(t *testing.T) {
	stubNikkiSettings(t, `[null,"1",null]`, true)
	const source = `
nikki-proxy-groups:
  - name: GROUP-A
    type: select
    proxies: [DIRECT]
nikki-rules:
  - RULE-SET,rules-a,GROUP-A
  - MATCH,DIRECT
rule-providers:
  rules-a:
    type: http
    behavior: domain
    format: mrs
    url: https://example.org/a.mrs
    path: ./rules/a.mrs
`
	const runtime = `
proxies:
  - name: node
    type: direct
proxy-groups:
  - name: GROUP-A
    type: select
    proxies: [DIRECT]
rule-providers:
  rules-a:
    type: http
    behavior: domain
    format: mrs
rules:
  - RULE-SET,rules-a,GROUP-A
  - MATCH,DIRECT
  - RULE-SET,rules-a,GROUP-A
`
	_, mux, path, rulesDir, applies := newRoutingGuardServer(t, "nikki", source, runtime)
	beforeInfo, before := rejectionBaseline(t, path)
	cache := filepath.Join(rulesDir, "a.mrs")
	if err := os.WriteFile(cache, []byte("cache"), 0600); err != nil {
		t.Fatal(err)
	}
	rec := routingGuardRequest(t, mux, http.MethodDelete, "/api/rules?name=rules-a&delete_file=true", nil, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "locations") || !strings.Contains(rec.Body.String(), "rules-a") {
		t.Fatalf("missing inherited reference diagnostic: %s", rec.Body.String())
	}
	assertRejectedWithoutWrite(t, path, beforeInfo, before, *applies)
	if _, err := os.Stat(cache); err != nil {
		t.Fatalf("rejected inherited unregister touched cache: %v", err)
	}
}

func TestRoutingGuardAllowsInheritedTargetEdit(t *testing.T) {
	stubNikkiSettings(t, `[null,"1",null]`, true)
	const source = `
nikki-proxy-groups:
  - name: MANAGED
    type: select
    proxies: [DIRECT]
nikki-rules:
  - MATCH,DIRECT
`
	const runtime = `
proxies:
  - name: node
    type: direct
proxy-groups:
  - name: MANAGED
    type: select
    proxies: [DIRECT]
  - name: INHERITED
    type: select
    proxies: [node]
rules:
  - MATCH,DIRECT
`
	s, mux, _, _, applies := newRoutingGuardServer(t, "nikki", source, runtime)
	routingGuardRequest(t, mux, http.MethodPut, "/api/proxy-groups",
		map[string]any{"old_name": "MANAGED", "proxies": []string{"INHERITED"}}, http.StatusOK)
	if *applies != 1 {
		t.Fatalf("applies = %d", *applies)
	}
	groups := s.editor.GetProxyGroupEntries()
	if len(groups) == 0 || len(groups[0].Proxies) != 1 || groups[0].Proxies[0] != "INHERITED" {
		t.Fatalf("inherited target was not saved: %+v", groups)
	}
}

func TestRoutingGuardSkipsRuntimeForNonRoutingEdit(t *testing.T) {
	stubNikkiSettings(t, `[null,"1",null]`, true)
	const source = `
nikki-proxy-groups:
  - name: MANAGED
    type: url-test
    proxies: [DIRECT]
nikki-rules:
  - MATCH,DIRECT
`
	// An unreadable effective path would fail any runtime overlay. This edit
	// changes no identity, dependency or reference, so it must not read it.
	s, mux, _, _, applies := newRoutingGuardServer(t, "nikki", source, "")
	s.effectivePath = filepath.Join(t.TempDir(), "missing.yaml")
	routingGuardRequest(t, mux, http.MethodPut, "/api/proxy-groups",
		map[string]any{"old_name": "MANAGED", "tolerance": 30}, http.StatusOK)
	if *applies != 1 {
		t.Fatalf("applies = %d", *applies)
	}
	if groups := s.editor.GetProxyGroupEntries(); len(groups) != 1 || groups[0].Tolerance == nil || *groups[0].Tolerance != 30 {
		t.Fatalf("tolerance edit was not saved: %+v", groups)
	}
}

func TestRoutingGuardRejectsDestructiveEditWithoutRuntime(t *testing.T) {
	stubNikkiSettings(t, `[null,"1",null]`, true)
	const source = `
nikki-proxy-groups:
  - name: PROXY
    type: select
    proxies: [DIRECT]
nikki-rules:
  - RULE-SET,rules-a,PROXY
  - MATCH,DIRECT
rule-providers:
  rules-a:
    type: http
    behavior: domain
    format: mrs
    url: https://example.org/a.mrs
    path: ./rules/a.mrs
`
	_, mux, path, rulesDir, applies := newRoutingGuardServer(t, "nikki", source, "")
	beforeInfo, before := rejectionBaseline(t, path)
	cache := filepath.Join(rulesDir, "a.mrs")
	if err := os.WriteFile(cache, []byte("cache"), 0600); err != nil {
		t.Fatal(err)
	}
	rec := routingGuardRequest(t, mux, http.MethodDelete, "/api/rules?name=rules-a&delete_file=true", nil, http.StatusConflict)
	if !strings.Contains(rec.Body.String(), "unavailable") {
		t.Fatalf("missing unavailable-runtime diagnostic: %s", rec.Body.String())
	}
	assertRejectedWithoutWrite(t, path, beforeInfo, before, *applies)
	if b, err := os.ReadFile(cache); err != nil || string(b) != "cache" {
		t.Fatalf("rejected destructive edit touched cache: %q %v", b, err)
	}
}

func TestRoutingGuardAllowsSafeInheritedUnregister(t *testing.T) {
	stubNikkiSettings(t, `[null,"1",null]`, true)
	const source = `
nikki-proxy-groups:
  - name: PROXY
    type: select
    proxies: [DIRECT]
nikki-rules:
  - RULE-SET,rules-a,PROXY
  - MATCH,DIRECT
rule-providers:
  rules-a:
    type: http
    behavior: domain
    format: mrs
    url: https://example.org/a.mrs
    path: ./rules/a.mrs
`
	const runtime = `
proxies:
  - name: node
    type: direct
proxy-groups:
  - name: PROXY
    type: select
    proxies: [DIRECT]
rule-providers:
  rules-a:
    type: http
    behavior: domain
    format: mrs
rules:
  - RULE-SET,rules-a,PROXY
  - MATCH,DIRECT
  - DOMAIN-SUFFIX,inherited.example,DIRECT
`
	s, mux, path, _, applies := newRoutingGuardServer(t, "nikki", source, runtime)
	routingGuardRequest(t, mux, http.MethodDelete, "/api/rules?name=rules-a", nil, http.StatusOK)
	if *applies != 1 {
		t.Fatalf("safe inherited unregister applies = %d", *applies)
	}
	if len(s.editor.GetRuleProviders()) != 0 || len(s.editor.GetRuleSetNames()) != 0 {
		t.Fatal("safe inherited unregister left provider or route")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}
