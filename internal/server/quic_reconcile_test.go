package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"miru/internal/config"
)

const quicTestBase = `
proxy-groups:
  - name: PROXY
    type: select
    proxies: [DIRECT]
  - name: ALT
    type: select
    proxies: [DIRECT]
rule-providers:
  A:
    type: http
    behavior: domain
    format: mrs
    url: https://example.org/a.mrs
    path: ./rules/a.mrs
  B:
    type: http
    behavior: domain
    format: mrs
    url: https://example.org/b.mrs
    path: ./rules/b.mrs
`

func newQuicTestServer(t *testing.T, rules string) (*Server, *http.ServeMux, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(quicTestBase+"rules:\n"+rules), 0600); err != nil {
		t.Fatal(err)
	}
	editor, err := config.NewYAMLEditor(path)
	if err != nil {
		t.Fatal(err)
	}
	rulesDir := filepath.Join(dir, "rules")
	if err := os.MkdirAll(rulesDir, 0700); err != nil {
		t.Fatal(err)
	}
	s := New(Config{Editor: editor, ConfigPath: path, RulesDir: rulesDir, Apply: func() error { return nil }})
	mux := http.NewServeMux()
	registerCurrentClientRoutes(s, mux)
	return s, mux, path
}

func quicRequest(t *testing.T, mux *http.ServeMux, method, path string, body any, want int) *httptest.ResponseRecorder {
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

func diskRules(t *testing.T, path string) []string {
	t.Helper()
	e, err := config.NewYAMLEditor(path)
	if err != nil {
		t.Fatal(err)
	}
	return e.GetRules()
}

func TestRawRuleQuicReconciliation(t *testing.T) {
	t.Run("delete last route removes block", func(t *testing.T) {
		_, mux, path := newQuicTestServer(t, `  - AND,((RULE-SET,A),(NETWORK,udp),(DST-PORT,443)),REJECT
  - RULE-SET,A,PROXY
  - RULE-SET,B,PROXY
  - MATCH,DIRECT
`)
		quicRequest(t, mux, http.MethodDelete, "/api/raw-rules?index=1", nil, http.StatusOK)
		want := []string{"RULE-SET,B,PROXY", "MATCH,DIRECT"}
		if got := diskRules(t, path); !slices.Equal(got, want) {
			t.Fatalf("rules = %q, want %q", got, want)
		}
	})

	t.Run("A to B edit reconciles both", func(t *testing.T) {
		_, mux, path := newQuicTestServer(t, `  - AND,((RULE-SET,A),(NETWORK,udp),(DST-PORT,443)),REJECT
  - RULE-SET,A,PROXY
  - RULE-SET,B,PROXY
  - MATCH,DIRECT
`)
		quicRequest(t, mux, http.MethodPut, "/api/raw-rules", map[string]any{"index": 1, "rule": "RULE-SET,B,PROXY"}, http.StatusOK)
		want := []string{"RULE-SET,B,PROXY", "RULE-SET,B,PROXY", "MATCH,DIRECT"}
		if got := diskRules(t, path); !slices.Equal(got, want) {
			t.Fatalf("rules = %q, want %q", got, want)
		}
	})

	t.Run("move first route keeps block with it", func(t *testing.T) {
		_, mux, path := newQuicTestServer(t, `  - AND,((RULE-SET,A),(NETWORK,udp),(DST-PORT,443)),REJECT
  - RULE-SET,A,PROXY
  - RULE-SET,B,PROXY
  - MATCH,DIRECT
`)
		quicRequest(t, mux, http.MethodPost, "/api/raw-rules/move", map[string]int{"from": 1, "to": 2}, http.StatusOK)
		want := []string{"RULE-SET,B,PROXY", "AND,((RULE-SET,A),(NETWORK,udp),(DST-PORT,443)),REJECT", "RULE-SET,A,PROXY", "MATCH,DIRECT"}
		if got := diskRules(t, path); !slices.Equal(got, want) {
			t.Fatalf("rules = %q, want %q", got, want)
		}
	})

	t.Run("duplicate and displaced blocks collapse", func(t *testing.T) {
		_, mux, path := newQuicTestServer(t, `  - RULE-SET,A,PROXY
  - AND,((RULE-SET,A),(NETWORK,udp),(DST-PORT,443)),REJECT
  - AND,((RULE-SET,A),(NETWORK,udp),(DST-PORT,443)),REJECT
  - RULE-SET,B,PROXY
  - MATCH,DIRECT
`)
		quicRequest(t, mux, http.MethodPost, "/api/raw-rules", map[string]any{"index": -1, "rule": "DOMAIN,new.example,PROXY"}, http.StatusOK)
		want := []string{
			"AND,((RULE-SET,A),(NETWORK,udp),(DST-PORT,443)),REJECT",
			"RULE-SET,A,PROXY",
			"RULE-SET,B,PROXY",
			"DOMAIN,new.example,PROXY",
			"MATCH,DIRECT",
		}
		if got := diskRules(t, path); !slices.Equal(got, want) {
			t.Fatalf("rules = %q, want %q", got, want)
		}
	})

	t.Run("same prefix and distinct casing stay independent", func(t *testing.T) {
		_, mux, path := newQuicTestServer(t, `  - AND,((RULE-SET,A),(NETWORK,udp),(DST-PORT,443)),REJECT
  - RULE-SET,a,PROXY
  - AND,((RULE-SET,AA),(NETWORK,udp),(DST-PORT,443)),REJECT
  - RULE-SET,AA,PROXY
  - MATCH,DIRECT
`)
		quicRequest(t, mux, http.MethodPost, "/api/raw-rules", map[string]any{"index": -1, "rule": "DOMAIN,new.example,PROXY"}, http.StatusOK)
		want := []string{
			"RULE-SET,a,PROXY",
			"AND,((RULE-SET,AA),(NETWORK,udp),(DST-PORT,443)),REJECT",
			"RULE-SET,AA,PROXY",
			"DOMAIN,new.example,PROXY",
			"MATCH,DIRECT",
		}
		if got := diskRules(t, path); !slices.Equal(got, want) {
			t.Fatalf("rules = %q, want %q", got, want)
		}
	})

	t.Run("top insert and move stay under global", func(t *testing.T) {
		_, mux, path := newQuicTestServer(t, `  - AND,((NETWORK,udp),(DST-PORT,443)),REJECT
  - RULE-SET,A,PROXY
  - DOMAIN,custom.example,PROXY
  - MATCH,DIRECT
`)
		quicRequest(t, mux, http.MethodPost, "/api/raw-rules", map[string]any{"index": 0, "rule": "DOMAIN,new.example,PROXY"}, http.StatusOK)
		want := []string{"AND,((NETWORK,udp),(DST-PORT,443)),REJECT", "DOMAIN,new.example,PROXY", "RULE-SET,A,PROXY", "DOMAIN,custom.example,PROXY", "MATCH,DIRECT"}
		if got := diskRules(t, path); !slices.Equal(got, want) {
			t.Fatalf("insert rules = %q, want %q", got, want)
		}
		quicRequest(t, mux, http.MethodPost, "/api/raw-rules/move", map[string]int{"from": 3, "to": 0}, http.StatusOK)
		want = []string{"AND,((NETWORK,udp),(DST-PORT,443)),REJECT", "DOMAIN,custom.example,PROXY", "DOMAIN,new.example,PROXY", "RULE-SET,A,PROXY", "MATCH,DIRECT"}
		if got := diskRules(t, path); !slices.Equal(got, want) {
			t.Fatalf("move rules = %q, want %q", got, want)
		}
	})
}

func TestRawRuleReservedQuicMutations(t *testing.T) {
	_, mux, path := newQuicTestServer(t, `  - AND,((RULE-SET,A),(NETWORK,udp),(DST-PORT,443)),REJECT
  - RULE-SET,A,PROXY
  - MATCH,DIRECT
`)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	managed := "AND,((RULE-SET,B),(NETWORK,udp),(DST-PORT,443)),REJECT"
	blockA := "AND,((RULE-SET,A),(NETWORK,udp),(DST-PORT,443)),REJECT"
	quicRequest(t, mux, http.MethodPost, "/api/raw-rules", map[string]any{"index": 0, "rule": managed}, http.StatusBadRequest)
	quicRequest(t, mux, http.MethodPut, "/api/raw-rules", map[string]any{"index": 1, "rule": managed}, http.StatusBadRequest)
	quicRequest(t, mux, http.MethodDelete, "/api/raw-rules?index=0", nil, http.StatusBadRequest)
	quicRequest(t, mux, http.MethodPost, "/api/raw-rules/move", map[string]int{"from": 0, "to": 2}, http.StatusBadRequest)
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("rejected mutation changed file: err=%v\n%s", err, after)
	}
	quicRequest(t, mux, http.MethodPut, "/api/raw-rules", map[string]any{"index": 0, "rule": blockA}, http.StatusOK)
	after, err = os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("unchanged managed save changed file: err=%v\n%s", err, after)
	}
}

func TestRulesQuicFlagsAndGlobalToggle(t *testing.T) {
	_, mux, path := newQuicTestServer(t, `  - RULE-SET,A,PROXY
  - MATCH,DIRECT
`)
	quicRequest(t, mux, http.MethodPost, "/api/rules", AddRuleRequest{
		Name: "A", Behavior: "domain", Format: "mrs", URL: "https://example.org/a.mrs", ProxyGroup: "PROXY", BlockQUIC: true,
	}, http.StatusOK)
	want := []string{"AND,((RULE-SET,A),(NETWORK,udp),(DST-PORT,443)),REJECT", "RULE-SET,A,PROXY", "MATCH,DIRECT"}
	if got := diskRules(t, path); !slices.Equal(got, want) {
		t.Fatalf("add rules = %q, want %q", got, want)
	}

	quicRequest(t, mux, http.MethodPut, "/api/rules", map[string]any{"name": "A", "proxy_group": "ALT"}, http.StatusOK)
	want = []string{"AND,((RULE-SET,A),(NETWORK,udp),(DST-PORT,443)),REJECT", "RULE-SET,A,ALT", "MATCH,DIRECT"}
	if got := diskRules(t, path); !slices.Equal(got, want) {
		t.Fatalf("omitted flag removed block: %q", got)
	}
	quicRequest(t, mux, http.MethodPut, "/api/rules", map[string]any{"name": "A", "proxy_group": "ALT", "block_quic": false}, http.StatusOK)
	want = []string{"RULE-SET,A,ALT", "MATCH,DIRECT"}
	if got := diskRules(t, path); !slices.Equal(got, want) {
		t.Fatalf("explicit false = %q, want %q", got, want)
	}
	quicRequest(t, mux, http.MethodPut, "/api/rules", map[string]any{"name": "A", "proxy_group": "ALT", "block_quic": true}, http.StatusOK)
	want = []string{"AND,((RULE-SET,A),(NETWORK,udp),(DST-PORT,443)),REJECT", "RULE-SET,A,ALT", "MATCH,DIRECT"}
	if got := diskRules(t, path); !slices.Equal(got, want) {
		t.Fatalf("explicit true = %q, want %q", got, want)
	}

	quicRequest(t, mux, http.MethodPost, "/api/domains", map[string]any{"domains": []string{"example.org"}, "proxy_group": "PROXY"}, http.StatusOK)
	want = []string{"AND,((RULE-SET,A),(NETWORK,udp),(DST-PORT,443)),REJECT", "RULE-SET,A,ALT", "DOMAIN-SUFFIX,example.org,PROXY", "MATCH,DIRECT"}
	if got := diskRules(t, path); !slices.Equal(got, want) {
		t.Fatalf("domains = %q, want %q", got, want)
	}

	quicRequest(t, mux, http.MethodPost, "/api/quic/global", map[string]bool{"enabled": true}, http.StatusOK)
	want = []string{"AND,((NETWORK,udp),(DST-PORT,443)),REJECT", "AND,((RULE-SET,A),(NETWORK,udp),(DST-PORT,443)),REJECT", "RULE-SET,A,ALT", "DOMAIN-SUFFIX,example.org,PROXY", "MATCH,DIRECT"}
	if got := diskRules(t, path); !slices.Equal(got, want) {
		t.Fatalf("global on = %q, want %q", got, want)
	}
	quicRequest(t, mux, http.MethodPost, "/api/raw-rules", map[string]any{"index": 0, "rule": "DOMAIN,top.example,PROXY"}, http.StatusOK)
	want = []string{"AND,((NETWORK,udp),(DST-PORT,443)),REJECT", "DOMAIN,top.example,PROXY", "AND,((RULE-SET,A),(NETWORK,udp),(DST-PORT,443)),REJECT", "RULE-SET,A,ALT", "DOMAIN-SUFFIX,example.org,PROXY", "MATCH,DIRECT"}
	if got := diskRules(t, path); !slices.Equal(got, want) {
		t.Fatalf("global top insert = %q, want %q", got, want)
	}
	quicRequest(t, mux, http.MethodPost, "/api/quic/global", map[string]bool{"enabled": false}, http.StatusOK)
	want = []string{"DOMAIN,top.example,PROXY", "AND,((RULE-SET,A),(NETWORK,udp),(DST-PORT,443)),REJECT", "RULE-SET,A,ALT", "DOMAIN-SUFFIX,example.org,PROXY", "MATCH,DIRECT"}
	if got := diskRules(t, path); !slices.Equal(got, want) {
		t.Fatalf("global off = %q, want %q", got, want)
	}

	quicRequest(t, mux, http.MethodDelete, "/api/rules?name=A", nil, http.StatusOK)
	want = []string{"DOMAIN,top.example,PROXY", "DOMAIN-SUFFIX,example.org,PROXY", "MATCH,DIRECT"}
	if got := diskRules(t, path); !slices.Equal(got, want) {
		t.Fatalf("delete = %q, want %q", got, want)
	}
}
