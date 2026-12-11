package server

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestProviderSourcePolicyRejectsRequestsWithoutMutation(t *testing.T) {
	_, mux, cfgPath, rulesDir := setupTestServer(t)
	before, _ := os.ReadFile(cfgPath)

	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/rules", `{"name":"rules2","behavior":"domain","format":"mrs","url":"http://127.0.0.1/rules2.mrs","proxy_group":"PROXY"}`},
		{http.MethodPost, "/api/rules", `{"name":"rules2","behavior":"domain","format":"mrs","url":"https://user:pass@example.com/rules2.mrs","proxy_group":"PROXY"}`},
		{http.MethodPost, "/api/proxy-providers", `{"name":"sub2","type":"http","url":"http://10.0.0.1/sub.yaml"}`},
		{http.MethodPost, "/api/proxy-providers", `{"name":"sub2","type":"http","url":"https://example.com/sub.yaml","health_check":{"enable":true,"url":"http://127.0.0.1/check"}}`},
	} {
		rec := requestJSON(t, mux, tc.method, tc.path, []byte(tc.body))
		if rec.Code < 400 || rec.Code >= 500 {
			t.Fatalf("%s %s returned %d: %s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
		after, _ := os.ReadFile(cfgPath)
		if !bytes.Equal(before, after) {
			t.Fatalf("refused %s changed the config:\n%s", tc.path, after)
		}
	}

	if rec := requestJSON(t, mux, http.MethodPost, "/api/proxy-providers", []byte(`{"name":"sub2","type":"http","url":"https://example.com/sub.yaml"}`)); rec.Code != http.StatusOK {
		t.Fatalf("valid proxy provider refused: %d: %s", rec.Code, rec.Body.String())
	}
	if rec := requestJSON(t, mux, http.MethodPost, "/api/rules", []byte(`{"name":"rules2","behavior":"domain","format":"mrs","url":"https://example.com/rules2.mrs","proxy_group":"PROXY"}`)); rec.Code != http.StatusOK {
		t.Fatalf("valid rule provider refused: %d: %s", rec.Code, rec.Body.String())
	}
	saved, _ := os.ReadFile(cfgPath)
	cache := filepath.Join(rulesDir, "rules2.mrs")
	if err := os.WriteFile(cache, []byte("cache"), 0600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		path string
		body string
	}{
		{"/api/rules", `{"name":"rules2","url":"http://10.0.0.1/rules2.mrs"}`},
		{"/api/proxy-providers", `{"old_name":"sub2","url":"https://user:pass@example.com/other.yaml"}`},
		{"/api/proxy-providers", `{"old_name":"sub2","health_check":{"url":"http://169.254.1.1/check","enable":true}}`},
	} {
		rec := requestJSON(t, mux, http.MethodPut, tc.path, []byte(tc.body))
		if rec.Code < 400 || rec.Code >= 500 {
			t.Fatalf("PUT %s returned %d: %s", tc.path, rec.Code, rec.Body.String())
		}
		after, _ := os.ReadFile(cfgPath)
		if !bytes.Equal(saved, after) {
			t.Fatalf("refused PUT changed the config:\n%s", after)
		}
	}
	if b, err := os.ReadFile(cache); err != nil || string(b) != "cache" {
		t.Fatalf("refused validation changed the cache: %q, %v", b, err)
	}
}

func TestRuleProviderReuseValidatesExistingSource(t *testing.T) {
	const unsafePath = `rules:
  - MATCH,DIRECT
rule-providers:
  alpha:
    type: http
    behavior: domain
    format: mrs
    url: https://example.com/alpha.mrs
    path: ../outside/alpha.mrs
`
	srv, mux, cfgPath, _ := newRuleCacheServer(t, unsafePath, "", func() error { return nil })
	before, _ := os.ReadFile(cfgPath)
	rec := requestJSON(t, mux, http.MethodPost, "/api/rules", []byte(`{"name":"alpha","behavior":"domain","format":"mrs","url":"https://example.com/alpha.mrs","proxy_group":"PROXY"}`))
	if rec.Code != http.StatusBadRequest || !bytes.Contains(rec.Body.Bytes(), []byte("path is invalid")) {
		t.Fatalf("unsafe reused provider returned %d: %s", rec.Code, rec.Body.String())
	}
	after, _ := os.ReadFile(cfgPath)
	if !bytes.Equal(before, after) {
		t.Fatalf("unsafe reuse changed the config:\n%s", after)
	}
	if len(srv.editor.GetRuleSetNames()) != 0 {
		t.Fatalf("unsafe reuse added a route: %+v", srv.editor.GetRuleSetNames())
	}

	const safePath = `rules:
  - MATCH,DIRECT
rule-providers:
  alpha:
    type: http
    behavior: domain
    format: mrs
    url: https://example.com/alpha.mrs
    path: ./rules/alpha.mrs
`
	_, safeMux, _, _ := newRuleCacheServer(t, safePath, "", func() error { return nil })
	rec = requestJSON(t, safeMux, http.MethodPost, "/api/rules", []byte(`{"name":"alpha","behavior":"domain","format":"mrs","url":"https://example.com/alpha.mrs","proxy_group":"PROXY"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("safe reused provider returned %d: %s", rec.Code, rec.Body.String())
	}
}

func TestProxyProviderPathStaysUnderProxyRoot(t *testing.T) {
	srv, mux, cfgPath, _ := setupTestServer(t)
	root := filepath.Join(srv.ruleHome(), "proxy_providers")

	before, _ := os.ReadFile(cfgPath)
	for _, payload := range []string{
		`{"name":"escape","type":"http","url":"https://example.com/escape.yaml","path":"../escape.yaml"}`,
		`{"name":"escape","type":"http","url":"https://example.com/escape.yaml","path":"/tmp/escape.yaml"}`,
		`{"name":"escape","type":"file","path":"./rules/escape.yaml"}`,
	} {
		if rec := requestJSON(t, mux, http.MethodPost, "/api/proxy-providers", []byte(payload)); rec.Code < 400 || rec.Code >= 500 {
			t.Fatalf("unsafe path accepted: %d: %s", rec.Code, rec.Body.String())
		}
		after, _ := os.ReadFile(cfgPath)
		if !bytes.Equal(before, after) {
			t.Fatalf("unsafe path changed config:\n%s", after)
		}
	}

	allowed := filepath.Join(root, "kept.yaml")
	if rec := requestJSON(t, mux, http.MethodPost, "/api/proxy-providers", []byte(`{"name":"kept","type":"http","url":"https://example.com/kept.yaml","path":"`+allowed+`"}`)); rec.Code != http.StatusOK {
		t.Fatalf("rooted absolute path refused: %d: %s", rec.Code, rec.Body.String())
	}
	if rec := requestJSON(t, mux, http.MethodPost, "/api/proxy-providers", []byte(`{"name":"local","type":"file","path":"./proxy_providers/local.yaml"}`)); rec.Code != http.StatusOK {
		t.Fatalf("rooted file provider refused: %d: %s", rec.Code, rec.Body.String())
	}

	before, _ = os.ReadFile(cfgPath)
	if rec := requestJSON(t, mux, http.MethodPut, "/api/proxy-providers", []byte(`{"old_name":"kept","path":"../escape.yaml"}`)); rec.Code < 400 || rec.Code >= 500 {
		t.Fatalf("unsafe PUT path accepted: %d: %s", rec.Code, rec.Body.String())
	}
	after, _ := os.ReadFile(cfgPath)
	if !bytes.Equal(before, after) {
		t.Fatalf("unsafe PUT path changed config:\n%s", after)
	}
}

func TestFileProviderPreviewUsesLocalBytesWithoutFetch(t *testing.T) {
	const providerConfig = `rules:
  - RULE-SET,local,PROXY
  - MATCH,DIRECT
rule-providers:
  local:
    type: file
    behavior: domain
    format: text
    path: ./rules/local.txt
    url: http://127.0.0.1/local.txt
`
	srv, mux, _, rulesDir := newRuleCacheServer(t, providerConfig, "", nil)
	if err := os.WriteFile(filepath.Join(rulesDir, "local.txt"), []byte("+.example.com\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var calls int
	srv.previewClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls++
		return nil, os.ErrDeadlineExceeded
	})}

	rec := requestJSON(t, mux, http.MethodPost, "/api/rules/preview", []byte(`{"provider":"local"}`))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"source":"local"`)) {
		t.Fatalf("local file preview returned %d: %s", rec.Code, rec.Body.String())
	}
	if calls != 0 {
		t.Fatalf("file provider preview made %d network calls", calls)
	}
}
