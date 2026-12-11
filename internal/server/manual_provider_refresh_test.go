package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

const manualRefreshYAML = `secret: isolated-controller
rules:
  - MATCH,DIRECT
rule-providers:
  "same name":
    type: http
    format: mrs
    behavior: domain
    url: https://example.org/a?token=hidden
  local:
    type: file
    path: ./rules/local.mrs
  inline:
    type: inline
    behavior: classical
    payload: [DOMAIN,example.org]
  unsafe:
    type: http
    url: http://127.0.0.1/local
proxy-providers:
  "same name":
    type: http
    url: https://example.org/b?token=hidden
  local:
    type: file
    path: ./proxy_providers/local.yaml
  unsafe-check:
    type: http
    url: https://example.org/safe
    health-check:
      enable: true
      url: http://127.0.0.1/local
`
const refreshRoute = "/api/providers/refresh"

func manualRefresh(t *testing.T, m *http.ServeMux, kind, name string) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"kind": kind, "name": name})
	return requestJSON(t, m, "POST", refreshRoute, b)
}
func TestSelectedManualRefreshNeverReloadsOrPublishes(t *testing.T) {
	for _, kind := range []string{"rules", "proxies"} {
		t.Run(kind, func(t *testing.T) {
			calls := []string{}
			mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls = append(calls, r.Method+" "+r.URL.EscapedPath())
				if r.Header.Get("Authorization") != "Bearer isolated-controller" {
					t.Error("wrong generation credential")
				}
				if r.Method == "PUT" {
					w.WriteHeader(204)
					return
				}
				if kind == "rules" {
					w.Write([]byte(`{"providers":{"same name":{"name":"same name","type":"Rule","vehicleType":"HTTP","behavior":"Domain","format":"Mrs","ruleCount":11,"updatedAt":"2026-01-02T03:04:05Z"},"unrelated":{"name":"not-visible"}}}`))
					return
				}
				w.Write([]byte(`{"name":"same name","type":"Proxy","vehicleType":"HTTP","updatedAt":"2026-01-02T03:04:05Z","proxies":[{"name":"not-visible"}],"testUrl":"secret"}`))
			}))
			defer mock.Close()
			s, m, path, _ := newRuleCacheServer(t, manualRefreshYAML, "", func() error { t.Fatal("manual refresh attempted full apply"); return nil })
			s.mihomoAPI = mock.URL
			w := manualRefresh(t, m, kind, "same name")
			if w.Code != 200 {
				t.Fatal(w.Code, w.Body.String())
			}
			op := s.traces.lookup(w.Header().Get("X-Miru-Operation"))
			if op == nil {
				t.Fatal("missing manual refresh trace")
			}
			trace := op.snapshot()
			if trace.Method != "provider_put" || trace.Providers != "ready" || trace.Status != "succeeded" || len(trace.Revision) != 64 {
				t.Fatal("wrong refresh evidence")
			}
			safe, _ := json.Marshal(trace)
			for _, secret := range []string{"same name", "not-visible", "isolated-controller", "https://"} {
				if strings.Contains(string(safe), secret) {
					t.Fatal("private provider details in diagnostics")
				}
			}
			wantGet := "/providers/rules"
			count := 11
			if kind == "proxies" {
				wantGet = "/providers/proxies/same%20name"
				count = 1
			}
			if strings.Join(calls, "|") != "PUT /providers/"+kind+"/same%20name|GET "+wantGet {
				t.Fatalf("controller calls %v", calls)
			}
			var v struct {
				Name, Kind string
				UpdatedAt  string `json:"updated_at"`
				Count      int
			}
			if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || v.Name != "same name" || v.Kind != kind || v.Count != count || v.UpdatedAt != "2026-01-02T03:04:05Z" {
				t.Fatal(v, err)
			}
			for _, bad := range []string{"not-visible", "secret", "hidden", "isolated-controller"} {
				if strings.Contains(w.Body.String(), bad) {
					t.Fatalf("leaked internal value: %s", bad)
				}
			}
			if b, err := os.ReadFile(path); err != nil || !bytes.Equal(b, []byte(manualRefreshYAML)) {
				t.Fatal("configuration changed")
			}
			if _, err := os.Stat(path + ".miru.bak"); !os.IsNotExist(err) {
				t.Fatal("refresh wrote a backup")
			}
		})
	}
}
func TestManualRefreshRejectsUnsupportedSelectors(t *testing.T) {
	s, m, _, _ := newRuleCacheServer(t, manualRefreshYAML, "", nil)
	s.httpClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid selector reached upstream")
		return nil, nil
	})}
	for _, tc := range []struct {
		k, n string
		code int
	}{{"rules", "local", 400}, {"rules", "inline", 400}, {"proxies", "local", 400}, {"proxies", "unsafe-check", 400}, {"rules", "unsafe", 400}, {"rules", "unknown", 404}, {"else", "same name", 400}, {"rules", "..", 400}, {"proxies", "a/b", 400}} {
		if w := manualRefresh(t, m, tc.k, tc.n); w.Code != tc.code {
			t.Fatalf("%v: %d %s", tc, w.Code, w.Body.String())
		}
	}
	for _, method := range []string{"GET", "HEAD", "PUT", "DELETE"} {
		if w := requestJSON(t, m, method, refreshRoute, nil); w.Code != 405 {
			t.Fatal(method, w.Code)
		}
	}
	if w := requestJSON(t, m, "POST", refreshRoute, []byte(`{"kind":"rules","name":"same name","url":"https://other.invalid"}`)); w.Code != 400 {
		t.Fatal(w.Code)
	}
	r := httptest.NewRequest("POST", refreshRoute, strings.NewReader(`{"kind":"rules","name":"same name"}`))
	r.Header.Set("If-Match", `"stale"`)
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r)
	if w.Code != 409 {
		t.Fatalf("stale selection %d", w.Code)
	}
}
func TestManualRefreshFailureAndMissingEvidence(t *testing.T) {
	for _, tc := range []struct {
		label, response string
		putCode, want   int
		timeout         bool
	}{
		{"rejected", "", 503, 502, false}, {"redirect", "", 307, 502, false}, {"old name", `{"name":"other","type":"Proxy","vehicleType":"HTTP","proxies":[{}],"updatedAt":"2026-01-02T03:04:05Z"}`, 204, 502, false},
		{"empty", `{"name":"same name","type":"Proxy","vehicleType":"HTTP","proxies":[],"updatedAt":"2026-01-02T03:04:05Z"}`, 204, 502, false}, {"timeout", "", 0, 504, true},
	} {
		t.Run(tc.label, func(t *testing.T) {
			s, m, _, _ := newRuleCacheServer(t, manualRefreshYAML, "", nil)
			var calls int
			if tc.timeout {
				s.mihomoAPI = "http://127.0.0.1:1"
				s.httpClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { calls++; return nil, context.DeadlineExceeded })}
			} else {
				mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls++
					if r.Method == "PUT" {
						if tc.putCode == 307 {
							w.Header().Set("Location", "/do-not-follow")
						}
						w.WriteHeader(tc.putCode)
						if tc.putCode != 204 {
							w.Write([]byte("private controller details"))
						}
						return
					}
					w.Write([]byte(tc.response))
				}))
				defer mock.Close()
				s.mihomoAPI = mock.URL
			}
			w := manualRefresh(t, m, "proxies", "same name")
			if w.Code != tc.want || strings.Contains(w.Body.String(), "private controller") {
				t.Fatal(w.Code, w.Body.String())
			}
			if tc.putCode != 204 && calls != 1 {
				t.Fatal("retried or followed", calls)
			}
			if tc.putCode == 204 && !strings.Contains(strings.ToLower(w.Body.String()), "accepted") {
				t.Fatal("did not distinguish accepted update", w.Body.String())
			}
		})
	}
}
func TestDuplicateManualRefreshCallsUpstreamOnlyOnce(t *testing.T) {
	s, m, _, _ := newRuleCacheServer(t, manualRefreshYAML, "", nil)
	entered, release := make(chan struct{}), make(chan struct{})
	var puts atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PUT" {
			if puts.Add(1) == 1 {
				close(entered)
				<-release
			}
			w.WriteHeader(204)
			return
		}
		w.Write([]byte(`{"providers":{"same name":{"name":"same name","type":"Rule","vehicleType":"HTTP","behavior":"Domain","format":"Mrs","ruleCount":1,"updatedAt":"2026-01-02T03:04:05Z"}}}`))
	}))
	defer mock.Close()
	s.mihomoAPI = mock.URL
	done := make(chan int, 1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		r := httptest.NewRequestWithContext(ctx, "POST", refreshRoute, strings.NewReader(`{"kind":"rules","name":"same name"}`))
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		done <- w.Code
	}()
	select {
	case <-entered:
	case c := <-done:
		t.Fatalf("first returned before controller: %d", c)
	}
	cancel() // Closing this browser cannot undo the update already sent.
	duplicate := manualRefresh(t, m, "rules", "same name")
	close(release)
	first := <-done
	if first != 200 || duplicate.Code != 409 || puts.Load() != 1 {
		t.Fatal(first, duplicate.Code, puts.Load())
	}
}

func TestManualRefreshStatusNeedsMatchingRulesOrNamedNodes(t *testing.T) {
	for _, tc := range []struct{ kind, body string }{
		{"rules", `{"providers":{"same name":{"name":"same name","type":"Rule","vehicleType":"HTTP","behavior":"IPCIDR","format":"Mrs","ruleCount":11,"updatedAt":"2026-01-02T03:04:05Z"}}}`},
		{"proxies", `{"name":"same name","type":"Proxy","vehicleType":"HTTP","updatedAt":"2026-01-02T03:04:05Z","proxies":[null]}`},
	} {
		s, m, _, _ := newRuleCacheServer(t, manualRefreshYAML, "", nil)
		c := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "PUT" {
				w.WriteHeader(204)
				return
			}
			w.Write([]byte(tc.body))
		}))
		s.mihomoAPI = c.URL
		w := manualRefresh(t, m, tc.kind, "same name")
		c.Close()
		if w.Code != 502 || !strings.Contains(w.Body.String(), "accepted") {
			t.Fatalf("unready %s: %d %s", tc.kind, w.Code, w.Body.String())
		}
	}
}

func TestManualRefreshNeverPresentsNewerGenerationAsConfirmed(t *testing.T) {
	s, m, path, _ := newRuleCacheServer(t, manualRefreshYAML, "", nil)
	c := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PUT" {
			if err := os.WriteFile(path, []byte(strings.Replace(manualRefreshYAML, "example.org/a", "example.org/replacement", 1)), 0600); err != nil {
				t.Error(err)
			}
			w.WriteHeader(204)
			return
		}
		w.Write([]byte(`{"providers":{"same name":{"name":"same name","type":"Rule","vehicleType":"HTTP","behavior":"Domain","format":"Mrs","ruleCount":1,"updatedAt":"2026-01-02T03:04:05Z"}}}`))
	}))
	defer c.Close()
	s.mihomoAPI = c.URL
	w := manualRefresh(t, m, "rules", "same name")
	if w.Code != 409 || !strings.Contains(w.Body.String(), "configuration changed") {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestManualRefreshWhileApplyingDoesNotTouchController(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	s, m, _, _ := newRuleCacheServer(t, manualRefreshYAML, "", func() error { close(entered); <-release; return nil })
	s.httpClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Error("update reached controller while applying")
		return nil, context.Canceled
	})}
	done := make(chan int, 1)
	go func() { done <- requestJSON(t, m, "POST", "/api/reload", nil).Code }()
	select {
	case <-entered:
	case c := <-done:
		t.Fatalf("expected apply hook, got %d", c)
	}
	w := manualRefresh(t, m, "rules", "same name")
	close(release)
	<-done
	if w.Code != 409 {
		t.Fatalf("update while applying: %d %s", w.Code, w.Body.String())
	}
}
