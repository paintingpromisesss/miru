package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"miru/internal/config"
)

func ruleIndex(i int) *int { return &i }

func readRuleSource(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestStructuredRulePlacement(t *testing.T) {
	_, mux, path := newQuicTestServer(t, `  - DOMAIN,first.example,PROXY
  - RULE-SET,A,PROXY
  - MATCH,DIRECT
`)
	add := func(name string, index *int, want int) {
		t.Helper()
		quicRequest(t, mux, http.MethodPost, "/api/rules", AddRuleRequest{
			Name: name, Behavior: "domain", Format: "mrs",
			URL: "https://example.org/" + strings.ToLower(name) + ".mrs", ProxyGroup: "PROXY", Index: index,
		}, want)
	}

	add("B", nil, http.StatusOK)
	want := []string{"DOMAIN,first.example,PROXY", "RULE-SET,A,PROXY", "RULE-SET,B,PROXY", "MATCH,DIRECT"}
	if got := diskRules(t, path); !slices.Equal(got, want) {
		t.Fatalf("default placement = %q, want %q", got, want)
	}

	add("B", ruleIndex(0), http.StatusOK)
	want = []string{"RULE-SET,B,PROXY", "DOMAIN,first.example,PROXY", "RULE-SET,A,PROXY", "MATCH,DIRECT"}
	if got := diskRules(t, path); !slices.Equal(got, want) {
		t.Fatalf("explicit placement = %q, want %q", got, want)
	}

	// An explicit position beyond MATCH is illegal even though it is in range.
	before := readRuleSource(t, path)
	add("A", ruleIndex(4), http.StatusBadRequest)
	add("A", ruleIndex(99), http.StatusBadRequest)
	add("A", ruleIndex(-2), http.StatusBadRequest)
	if after := readRuleSource(t, path); !bytes.Equal(before, after) {
		t.Fatalf("rejected placement changed file: %s", after)
	}
}

func TestStructuredRuleEditPosition(t *testing.T) {
	_, mux, path := newQuicTestServer(t, `  - RULE-SET,A,PROXY
  - DOMAIN,first.example,PROXY
  - MATCH,DIRECT
`)
	put := func(index *int, want int) {
		t.Helper()
		quicRequest(t, mux, http.MethodPut, "/api/rules", map[string]any{
			"name": "A", "proxy_group": "ALT", "index": index,
		}, want)
	}

	put(nil, http.StatusOK)
	if got := diskRules(t, path); !slices.Equal(got, []string{"RULE-SET,A,ALT", "DOMAIN,first.example,PROXY", "MATCH,DIRECT"}) {
		t.Fatalf("omitted index moved route: %q", got)
	}
	put(ruleIndex(2), http.StatusOK)
	want := []string{"DOMAIN,first.example,PROXY", "RULE-SET,A,ALT", "MATCH,DIRECT"}
	if got := diskRules(t, path); !slices.Equal(got, want) {
		t.Fatalf("explicit index = %q, want %q", got, want)
	}

	before := readRuleSource(t, path)
	put(ruleIndex(3), http.StatusBadRequest)
	put(ruleIndex(-2), http.StatusBadRequest)
	put(ruleIndex(99), http.StatusBadRequest)
	if after := readRuleSource(t, path); !bytes.Equal(before, after) {
		t.Fatalf("rejected edit changed file: %s", after)
	}
}

func TestDomainBatchPlacementStaysContiguous(t *testing.T) {
	_, mux, path := newQuicTestServer(t, `  - DOMAIN-SUFFIX,existing.example,PROXY
  - MATCH,DIRECT
`)
	quicRequest(t, mux, http.MethodPost, "/api/domains", map[string]any{
		"domains":     []string{"one.example", "two.example", "one.example"},
		"proxy_group": "PROXY", "index": 0,
	}, http.StatusOK)
	want := []string{
		"DOMAIN-SUFFIX,one.example,PROXY",
		"DOMAIN-SUFFIX,two.example,PROXY",
		"DOMAIN-SUFFIX,existing.example,PROXY",
		"MATCH,DIRECT",
	}
	if got := diskRules(t, path); !slices.Equal(got, want) {
		t.Fatalf("explicit domain batch = %q, want %q", got, want)
	}

	// Default placement appends before MATCH in submitted order.
	quicRequest(t, mux, http.MethodPost, "/api/domains", map[string]any{
		"domains": []string{"three.example", "four.example"}, "proxy_group": "PROXY",
	}, http.StatusOK)
	want = []string{
		"DOMAIN-SUFFIX,one.example,PROXY",
		"DOMAIN-SUFFIX,two.example,PROXY",
		"DOMAIN-SUFFIX,existing.example,PROXY",
		"DOMAIN-SUFFIX,three.example,PROXY",
		"DOMAIN-SUFFIX,four.example,PROXY",
		"MATCH,DIRECT",
	}
	if got := diskRules(t, path); !slices.Equal(got, want) {
		t.Fatalf("default domain batch = %q, want %q", got, want)
	}

	before := readRuleSource(t, path)
	for _, index := range []int{6, 99, -2} {
		quicRequest(t, mux, http.MethodPost, "/api/domains", map[string]any{
			"domains": []string{"bad.example"}, "proxy_group": "PROXY", "index": index,
		}, http.StatusBadRequest)
	}
	if after := readRuleSource(t, path); !bytes.Equal(before, after) {
		t.Fatalf("rejected domain placement changed file: %s", after)
	}
}

func TestRawRuleIndexValidation(t *testing.T) {
	_, mux, path := newQuicTestServer(t, `  - DOMAIN,first.example,PROXY
  - MATCH,DIRECT
`)
	quicRequest(t, mux, http.MethodPost, "/api/raw-rules", map[string]any{
		"rule": "DOMAIN,default.example,PROXY",
	}, http.StatusOK)
	want := []string{"DOMAIN,first.example,PROXY", "DOMAIN,default.example,PROXY", "MATCH,DIRECT"}
	if got := diskRules(t, path); !slices.Equal(got, want) {
		t.Fatalf("omitted raw index = %q, want %q", got, want)
	}

	before := readRuleSource(t, path)
	for _, index := range []int{99, -2} {
		quicRequest(t, mux, http.MethodPost, "/api/raw-rules", map[string]any{
			"rule": "DOMAIN,bad.example,PROXY", "index": index,
		}, http.StatusBadRequest)
	}
	if after := readRuleSource(t, path); !bytes.Equal(before, after) {
		t.Fatalf("rejected raw index changed file: %s", after)
	}
}

func TestStandaloneMatchGuards(t *testing.T) {
	_, mux, path := newQuicTestServer(t, `  - DOMAIN,first.example,PROXY
  - MATCH,DIRECT
`)
	request := func(method, target string, body any, want int) {
		t.Helper()
		quicRequest(t, mux, method, target, body, want)
	}

	before := readRuleSource(t, path)
	request(http.MethodPost, "/api/raw-rules", map[string]any{"index": 2, "rule": "MATCH,DIRECT"}, http.StatusBadRequest)
	request(http.MethodPost, "/api/raw-rules", map[string]any{"index": 2, "rule": "DOMAIN,after.example,PROXY"}, http.StatusBadRequest)
	request(http.MethodPut, "/api/raw-rules", map[string]any{"index": 0, "rule": "MATCH,PROXY"}, http.StatusBadRequest)
	request(http.MethodPut, "/api/raw-rules", map[string]any{"index": 1, "rule": "DOMAIN,rewritten.example,PROXY"}, http.StatusBadRequest)
	request(http.MethodDelete, "/api/raw-rules?index=1", nil, http.StatusBadRequest)
	request(http.MethodPost, "/api/raw-rules/move", map[string]any{"from": 1, "to": 0}, http.StatusBadRequest)
	request(http.MethodPost, "/api/raw-rules/move", map[string]any{"from": 0, "to": 1}, http.StatusBadRequest)
	if after := readRuleSource(t, path); !bytes.Equal(before, after) {
		t.Fatalf("rejected MATCH mutation changed file: %s", after)
	}

	// The existing fallback target is editable in place.
	request(http.MethodPut, "/api/raw-rules", map[string]any{"index": 1, "rule": "MATCH,REJECT"}, http.StatusOK)
	want := []string{"DOMAIN,first.example,PROXY", "MATCH,REJECT"}
	if got := diskRules(t, path); !slices.Equal(got, want) {
		t.Fatalf("fallback edit = %q, want %q", got, want)
	}

	// With no fallback, a new one is accepted only as the last route.
	_, mux, path = newQuicTestServer(t, `  - DOMAIN,first.example,PROXY
`)
	request(http.MethodPost, "/api/raw-rules", map[string]any{"index": 0, "rule": "MATCH,DIRECT"}, http.StatusBadRequest)
	request(http.MethodPost, "/api/raw-rules", map[string]any{"index": 1, "rule": "MATCH,DIRECT"}, http.StatusOK)
	want = []string{"DOMAIN,first.example,PROXY", "MATCH,DIRECT"}
	if got := diskRules(t, path); !slices.Equal(got, want) {
		t.Fatalf("new terminal fallback = %q, want %q", got, want)
	}
}

func TestGlobalQuicAndExplicitPlacement(t *testing.T) {
	_, mux, path := newQuicTestServer(t, `  - AND,((NETWORK,udp),(DST-PORT,443)),REJECT
  - AND,((RULE-SET,A),(NETWORK,udp),(DST-PORT,443)),REJECT
  - RULE-SET,A,PROXY
  - MATCH,DIRECT
`)
	quicRequest(t, mux, http.MethodPost, "/api/rules", AddRuleRequest{
		Name: "B", Behavior: "domain", Format: "mrs",
		URL: "https://example.org/b.mrs", ProxyGroup: "PROXY", Index: ruleIndex(0),
	}, http.StatusOK)
	want := []string{
		"AND,((NETWORK,udp),(DST-PORT,443)),REJECT",
		"RULE-SET,B,PROXY",
		"AND,((RULE-SET,A),(NETWORK,udp),(DST-PORT,443)),REJECT",
		"RULE-SET,A,PROXY",
		"MATCH,DIRECT",
	}
	if got := diskRules(t, path); !slices.Equal(got, want) {
		t.Fatalf("global/per-set placement = %q, want %q", got, want)
	}
	before := readRuleSource(t, path)
	quicRequest(t, mux, http.MethodPost, "/api/rules", AddRuleRequest{
		Name: "A", Behavior: "domain", Format: "mrs",
		URL: "https://example.org/a.mrs", ProxyGroup: "PROXY", Index: ruleIndex(5),
	}, http.StatusBadRequest)
	if after := readRuleSource(t, path); !bytes.Equal(before, after) {
		t.Fatalf("rejected placement after MATCH changed file: %s", after)
	}
}

func TestMalformedRuleSequenceRejectsPositionalEdits(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/config.yaml"
	source := `rules:
  - DOMAIN,first.example,PROXY
  - kind: opaque
  - MATCH,DIRECT
`
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	editor, err := config.NewYAMLEditor(path)
	if err != nil {
		t.Fatal(err)
	}
	for name, call := range map[string]func() error{
		"insert": func() error { return editor.AddRuleRaw("DOMAIN,new.example,PROXY", 0) },
		"update": func() error {
			_, err := editor.UpdateRuleAt(0, "DOMAIN,changed.example,PROXY")
			return err
		},
		"delete": func() error { return editor.DeleteRuleAt(0) },
		"move":   func() error { return editor.MoveRule(0, 2) },
	} {
		if err := call(); err == nil || !strings.Contains(err.Error(), "non-string entries") {
			t.Fatalf("%s on malformed sequence: %v", name, err)
		}
	}
	if data := readRuleSource(t, path); string(data) != source {
		t.Fatalf("malformed sequence mutated: %s", data)
	}

	_, mux, _ := newRulePlacementServer(t, source)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/raw-rules", strings.NewReader(`{"index":0,"rule":"DOMAIN,changed.example,PROXY"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed positional API = %d: %s", rec.Code, rec.Body.String())
	}
}

func newRulePlacementServer(t *testing.T, source string) (*Server, *http.ServeMux, string) {
	t.Helper()
	dir := t.TempDir()
	path := dir + "/config.yaml"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	editor, err := config.NewYAMLEditor(path)
	if err != nil {
		t.Fatal(err)
	}
	s := New(Config{Editor: editor, ConfigPath: path, Apply: func() error { return nil }})
	mux := http.NewServeMux()
	registerCurrentClientRoutes(s, mux)
	return s, mux, path
}

func TestNikkiLegacyMatchRemovalAndNewFallbackRejection(t *testing.T) {
	stubNikkiSettings(t, `[null,"1",null]`, true)
	const source = `
nikki-proxy-groups:
  - name: PROXY
    type: select
    proxies: [DIRECT]
nikki-rules:
  - DOMAIN,editable.example,PROXY
  - MATCH,DIRECT
`
	const runtime = `
proxy-groups:
  - name: PROXY
    type: select
    proxies: [DIRECT]
rules:
  - DOMAIN,editable.example,PROXY
  - MATCH,DIRECT
  - DOMAIN-SUFFIX,subscription.example,DIRECT
  - MATCH,DIRECT
`
	s, mux, path, _, applies := newRoutingGuardServer(t, "nikki", source, runtime)
	before := readRuleSource(t, path)
	runtimeBefore := readRuleSource(t, s.effectivePath)
	for name, req := range map[string]struct {
		method string
		target string
		body   any
	}{
		"edit fallback": {http.MethodPut, "/api/raw-rules", map[string]any{"index": 1, "rule": "MATCH,REJECT"}},
		"move fallback": {http.MethodPost, "/api/raw-rules/move", map[string]any{"from": 1, "to": 0}},
		"insert behind": {http.MethodPost, "/api/raw-rules", map[string]any{"index": 2, "rule": "DOMAIN,behind.example,PROXY"}},
	} {
		rec := routingGuardRequest(t, mux, req.method, req.target, req.body, http.StatusBadRequest)
		if !strings.Contains(rec.Body.String(), "MATCH") {
			t.Fatalf("%s diagnostic: %s", name, rec.Body.String())
		}
	}
	if after := readRuleSource(t, path); !bytes.Equal(before, after) || *applies != 0 {
		t.Fatalf("rejected Nikki MATCH mutation wrote=%s applies=%d", after, *applies)
	}

	// A new MATCH is rejected even when there is no editable fallback.
	routingGuardRequest(t, mux, http.MethodDelete, "/api/raw-rules?index=1", nil, http.StatusOK)
	rec := routingGuardRequest(t, mux, http.MethodPost, "/api/raw-rules", map[string]any{"index": 1, "rule": "MATCH,DIRECT"}, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "cannot add MATCH") {
		t.Fatalf("new Nikki fallback diagnostic: %s", rec.Body.String())
	}
	// The subscription suffix keeps the inherited fallback untouched.
	if runtimeAfter := readRuleSource(t, s.effectivePath); !bytes.Equal(runtimeBefore, runtimeAfter) {
		t.Fatalf("legacy MATCH removal touched the runtime:\n%s", runtimeAfter)
	}
	sourceAfter := readRuleSource(t, path)
	if strings.Contains(string(sourceAfter), "MATCH") {
		t.Fatalf("legacy MATCH removal left a fallback:\n%s", sourceAfter)
	}

	// Adding a managed route at the end is legal; it stays before the inherited
	// subscription suffix, which is never copied into the mixin.
	rec = routingGuardRequest(t, mux, http.MethodPost, "/api/raw-rules", map[string]any{
		"rule": "DOMAIN,new.example,PROXY",
	}, http.StatusOK)
	if rec.Code != http.StatusOK {
		t.Fatalf("route before inherited suffix: %s", rec.Body.String())
	}
	nikkiEditor, err := config.NewModeEditor(path, "nikki")
	if err != nil {
		t.Fatal(err)
	}
	if got := nikkiEditor.GetRules(); !slices.Equal(got, []string{"DOMAIN,editable.example,PROXY", "DOMAIN,new.example,PROXY"}) {
		t.Fatalf("rules after removal = %q", got)
	}
}

func TestMalformedIndexJSONIsRejected(t *testing.T) {
	_, mux, _ := newRulePlacementServer(t, "rules:\n  - MATCH,DIRECT\n")
	for _, body := range []string{`{"rule":"DOMAIN,a.example,PROXY","index":"first"}`, `{"rule":"DOMAIN,a.example,PROXY","index":1.5}`} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/raw-rules", strings.NewReader(body)))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("malformed index %s = %d: %s", body, rec.Code, rec.Body.String())
		}
	}
}
