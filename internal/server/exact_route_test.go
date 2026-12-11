package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"miru/internal/config"
)

const exactFirst = "RULE-SET,A,PROXY,src"
const exactSecond = " rUlE-sEt , A ,  ALT  , SrC , NO-ReSolVe , future "

func exactRouteFixture(t *testing.T) (*http.ServeMux, string, *int) {
	t.Helper()
	s, _, path := newQuicTestServer(t, "  - "+exactFirst+"\n  - DOMAIN,other.example,DIRECT\n  - '"+exactSecond+"' # keep this comment\n  - MATCH,DIRECT\n")
	source := string(readRuleSource(t, path))
	source = strings.Replace(source, "behavior: domain\n    format: mrs", "behavior: classical\n    format: text", 1)
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	count := new(int)
	s.apply = func() error { *count++; return nil }
	mux := http.NewServeMux()
	s.RegisterRoutes(mux) // actual public contract, no synthetic revision headers
	return mux, path, count
}

func exactRevision(t *testing.T, mux *http.ServeMux) string {
	t.Helper()
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/local", nil))
	var v struct{ Revision string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Revision == "" {
		t.Fatalf("revision: %d %s", w.Code, w.Body.String())
	}
	return v.Revision
}

func exactEdit(t *testing.T, mux *http.ServeMux, rev, expected, body string, status int) {
	t.Helper()
	r := httptest.NewRequest(http.MethodPut, "/api/rules", strings.NewReader(body))
	r.Header.Set("If-Match", rev)
	if expected != "" {
		r.Header.Set(expectedRuleHeader, url.PathEscape(expected))
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("edit %s: %d, want %d: %s", body, w.Code, status, w.Body.String())
	}
}

func TestEditExactRuleSetRoute(t *testing.T) {
	mux, path, count := exactRouteFixture(t)
	exactEdit(t, mux, exactRevision(t, mux), exactSecond, `{"name":"A","route_index":2,"index":0,"proxy_group":"DIRECT","no_resolve":true}`, 200)
	moved := strings.Replace(exactSecond, "  ALT  ", "  DIRECT  ", 1)
	want := []string{moved, exactFirst, "DOMAIN,other.example,DIRECT", "MATCH,DIRECT"}
	if got := diskRules(t, path); !slices.Equal(got, want) {
		t.Fatalf("moved wrong row or normalized options: %q, want %q", got, want)
	}
	if !strings.Contains(string(readRuleSource(t, path)), "# keep this comment") {
		t.Fatal("lost YAML comment")
	}
	exactEdit(t, mux, exactRevision(t, mux), moved, `{"name":"A","route_index":0,"no_resolve":false}`, 200)
	want[0] = strings.Replace(moved, ", NO-ReSolVe ", "", 1)
	if got := diskRules(t, path); !slices.Equal(got, want) {
		t.Fatalf("clear: %q, want %q", got, want)
	}
	exactEdit(t, mux, exactRevision(t, mux), want[0], `{"name":"A","route_index":0,"no_resolve":true}`, 200)
	want[0] += ",no-resolve"
	if got := diskRules(t, path); !slices.Equal(got, want) || *count != 3 {
		t.Fatalf("restore: %q, want %q; applies=%d", got, want, *count)
	}
}

func TestExactRouteRejectsAmbiguousAndStaleWrites(t *testing.T) {
	for _, test := range []struct {
		name, expected, body string
		status               int
	}{
		{"ambiguous", "", "{\"name\":\"A\",\"proxy_group\":\"DIRECT\"}", 409},
		{"missing original", "", "{\"name\":\"A\",\"route_index\":2,\"proxy_group\":\"DIRECT\"}", 428},
		{"different original", exactFirst, "{\"name\":\"A\",\"route_index\":2,\"proxy_group\":\"DIRECT\"}", 409},
		{"different provider", exactSecond, "{\"name\":\"B\",\"route_index\":2,\"proxy_group\":\"DIRECT\"}", 409},
		{"negative source", exactSecond, "{\"name\":\"A\",\"route_index\":-1,\"proxy_group\":\"DIRECT\"}", 400},
		{"past terminal", exactSecond, "{\"name\":\"A\",\"route_index\":2,\"index\":4,\"proxy_group\":\"DIRECT\"}", 400},
		{"stale revision", exactSecond, "{\"name\":\"A\",\"route_index\":2,\"no_resolve\":false}", 409},
	} {
		t.Run(test.name, func(t *testing.T) {
			mux, path, count := exactRouteFixture(t)
			before := readRuleSource(t, path)
			r := exactRevision(t, mux)
			if test.name == "stale revision" {
				r = "\"stale\""
			}
			exactEdit(t, mux, r, test.expected, test.body, test.status)
			if !bytes.Equal(before, readRuleSource(t, path)) || *count != 0 {
				t.Fatal("rejected edit wrote or applied")
			}
		})
	}
}

func TestClassicalRulesetCreationSupportsNoResolve(t *testing.T) {
	_, mux, path := newQuicTestServer(t, "  - MATCH,DIRECT\n")
	quicRequest(t, mux, http.MethodPost, "/api/rules", map[string]any{"name": "classical", "url": "https://example.org/c.txt", "format": "text", "behavior": "classical", "proxy_group": "PROXY", "no_resolve": true}, 200)
	if got := diskRules(t, path); !slices.Equal(got, []string{"RULE-SET,classical,PROXY,no-resolve", "MATCH,DIRECT"}) {
		t.Fatalf("classical: %q", got)
	}
}

func TestExactRouteNikkiLeavesInheritedRowsAlone(t *testing.T) {
	stubNikkiSettings(t, `[null,"1",null]`, true)
	const local = `
rule-providers:
  Shared: {type: file, behavior: classical, format: text, path: ./rules/shared.txt}
nikki-rules:
  - RULE-SET,Shared,DIRECT,src
  - ' rule-set , Shared , REJECT , No-Resolve , src '
`
	const inherited = "  - DOMAIN-SUFFIX,inherited.example,DIRECT\n  - MATCH,DIRECT\n"
	runtime := strings.Replace(local, "nikki-rules:", "rules:", 1) + inherited
	s, _, path, _, count := newRoutingGuardServer(t, "nikki", local, runtime)
	mux := http.NewServeMux()
	s.RegisterRoutes(mux)
	const selected = " rule-set , Shared , REJECT , No-Resolve , src "
	exactEdit(t, mux, exactRevision(t, mux), selected, `{"name":"Shared","route_index":1,"index":0,"proxy_group":"GLOBAL"}`, 200)
	editor, err := config.NewModeEditor(path, "nikki")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{strings.Replace(selected, " REJECT ", " GLOBAL ", 1), "RULE-SET,Shared,DIRECT,src"}
	if !slices.Equal(editor.GetRules(), want) || string(readRuleSource(t, s.effectivePath)) != runtime || *count != 1 {
		t.Fatalf("managed=%q runtime changed=%v applies=%d", editor.GetRules(), string(readRuleSource(t, s.effectivePath)) != runtime, *count)
	}
}
