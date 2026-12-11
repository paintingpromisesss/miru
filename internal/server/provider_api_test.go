package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func requestJSON(t *testing.T, mux *http.ServeMux, method, path string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func localResponse(t *testing.T, mux *http.ServeMux) map[string]interface{} {
	t.Helper()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/local", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/local returned %d: %s", rec.Code, rec.Body.String())
	}
	var body map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode /api/local: %v", err)
	}
	return body
}

func proxyProvidersFromLocal(t *testing.T, mux *http.ServeMux) []map[string]interface{} {
	t.Helper()
	items, _ := localResponse(t, mux)["proxy_providers"].([]interface{})
	var out []map[string]interface{}
	for _, item := range items {
		if m, ok := item.(map[string]interface{}); ok {
			out = append(out, m)
		}
	}
	return out
}

func TestProxyProviderPostDefaultsAndValidation(t *testing.T) {
	_, mux, cfgPath, _ := setupTestServer(t)

	for _, name := range []string{"p1", "p2"} {
		body := []byte(`{"name":"` + name + `","type":"http","url":"https://example.com/` + name + `.yaml"}`)
		if rec := requestJSON(t, mux, http.MethodPost, "/api/proxy-providers", body); rec.Code != http.StatusOK {
			t.Fatalf("POST %s failed: %d: %s", name, rec.Code, rec.Body.String())
		}
	}
	providers := proxyProvidersFromLocal(t, mux)
	paths := map[string]string{}
	for _, provider := range providers {
		paths[provider["name"].(string)], _ = provider["path"].(string)
	}
	if paths["p1"] == "" || paths["p2"] == "" || paths["p1"] == paths["p2"] {
		t.Fatalf("default paths are not distinct: %+v", paths)
	}
	if !strings.Contains(paths["p1"], "p1") || !strings.Contains(paths["p2"], "p2") {
		t.Fatalf("default paths do not contain provider names: %+v", paths)
	}

	body := []byte(`{"name":"legacy","type":"http","url":"https://example.com/legacy.yaml","health_check":{"enable":true,"expected_status":204}}`)
	if rec := requestJSON(t, mux, http.MethodPost, "/api/proxy-providers", body); rec.Code != http.StatusOK {
		t.Fatalf("POST numeric expected_status failed: %d: %s", rec.Code, rec.Body.String())
	}
	saved, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(saved), `expected-status: "204"`) {
		t.Fatalf("numeric expected_status was not stored as a string:\n%s", saved)
	}
	for _, provider := range proxyProvidersFromLocal(t, mux) {
		if provider["name"] == "legacy" {
			hc, _ := provider["health_check"].(map[string]interface{})
			if hc["expected_status"] != "204" {
				t.Fatalf("expected_status not returned as string: %+v", hc)
			}
		}
	}

	before, _ := os.ReadFile(cfgPath)
	for _, payload := range []string{
		`{"name":"bad","type":"http","url":"https://example.com/bad.yaml","health_check":{"expected_status":"2xx"}}`,
		`{"name":"bad","type":"socks","url":"https://example.com/bad.yaml"}`,
		`{"name":"bad/name","type":"http","url":"https://example.com/bad.yaml"}`,
		`{"name":"bad","type":"http"}`,
	} {
		if rec := requestJSON(t, mux, http.MethodPost, "/api/proxy-providers", []byte(payload)); rec.Code < 400 || rec.Code >= 500 {
			t.Fatalf("expected POST %s to return 4xx, got %d: %s", payload, rec.Code, rec.Body.String())
		}
		after, _ := os.ReadFile(cfgPath)
		if !bytes.Equal(before, after) {
			t.Fatalf("invalid POST changed the config file:\n%s", after)
		}
	}
}

func TestProxyProviderPutPartialPreservesYAML(t *testing.T) {
	srv, mux, cfgPath, _ := setupTestServer(t)
	content := `# top comment
proxy-providers:
  # provider comment
  sub1:
    type: http
    url: "https://example.com/sub.yaml"
    path: ./proxy_providers/sub1.yaml
    interval: 3600
    override:
      udp: true
    header:
      User-Agent:
        - test
    dialer-proxy: DIRECT
    payload:
      - a.example.com
    size-limit: 100
    health-check:
      enable: true
      url: http://cp.cloudflare.com/generate_204
      interval: 300
      expected-status: 204
      custom-key: keep
`
	if err := os.WriteFile(cfgPath, []byte(content), 0600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if err := srv.editor.ReloadFromDisk(); err != nil {
		t.Fatalf("reload: %v", err)
	}

	if rec := requestJSON(t, mux, http.MethodPut, "/api/proxy-providers", []byte(`{"old_name":"sub1","interval":7200}`)); rec.Code != http.StatusOK {
		t.Fatalf("partial PUT failed: %d: %s", rec.Code, rec.Body.String())
	}
	saved, _ := os.ReadFile(cfgPath)
	for _, want := range []string{"# top comment", "# provider comment", "override:", "header:", "dialer-proxy:", "payload:", "size-limit:", "interval: 7200", "expected-status: 204", "path: ./proxy_providers/sub1.yaml"} {
		if !strings.Contains(string(saved), want) {
			t.Errorf("partial PUT lost %q:\n%s", want, saved)
		}
	}
	if strings.Contains(string(saved), `expected-status: "204"`) {
		t.Errorf("untouched numeric status was rewritten:\n%s", saved)
	}

	before, _ := os.ReadFile(cfgPath)
	for _, payload := range []string{
		`{"old_name":"sub1","health_check":{"expected_status":"600"}}`,
		`{"old_name":"sub1","type":"socks"}`,
	} {
		if rec := requestJSON(t, mux, http.MethodPut, "/api/proxy-providers", []byte(payload)); rec.Code < 400 || rec.Code >= 500 {
			t.Fatalf("expected PUT %s to return 4xx, got %d: %s", payload, rec.Code, rec.Body.String())
		}
		after, _ := os.ReadFile(cfgPath)
		if !bytes.Equal(before, after) {
			t.Fatalf("invalid PUT changed the config file:\n%s", after)
		}
	}

	if rec := requestJSON(t, mux, http.MethodPut, "/api/proxy-providers", []byte(`{"old_name":"sub1","path":""}`)); rec.Code != http.StatusOK {
		t.Fatalf("PUT with empty path failed: %d: %s", rec.Code, rec.Body.String())
	}
	saved, _ = os.ReadFile(cfgPath)
	if !strings.Contains(string(saved), "path: ./proxy_providers/sub1.yaml") {
		t.Errorf("empty PUT path changed the existing path:\n%s", saved)
	}

	if rec := requestJSON(t, mux, http.MethodPut, "/api/proxy-providers", []byte(`{"old_name":"sub1","filter":"keep-me","proxy":"DIRECT"}`)); rec.Code != http.StatusOK {
		t.Fatalf("PUT setting optional fields failed: %d: %s", rec.Code, rec.Body.String())
	}
	if rec := requestJSON(t, mux, http.MethodPut, "/api/proxy-providers", []byte(`{"old_name":"sub1","filter":"","proxy":"","health_check":{"expected_status":""}}`)); rec.Code != http.StatusOK {
		t.Fatalf("PUT clearing optional fields failed: %d: %s", rec.Code, rec.Body.String())
	}
	saved, _ = os.ReadFile(cfgPath)
	for _, gone := range []string{"filter:", "\n    proxy:", "expected-status:"} {
		if strings.Contains(string(saved), gone) {
			t.Errorf("explicit empty value did not clear %q:\n%s", gone, saved)
		}
	}
	for _, want := range []string{"health-check:", "enable: true", "custom-key: keep"} {
		if !strings.Contains(string(saved), want) {
			t.Errorf("clearing optional fields lost %q:\n%s", want, saved)
		}
	}
}

func TestRuleProviderApiUsesSharedValidation(t *testing.T) {
	_, mux, cfgPath, _ := setupTestServer(t)

	valid := []byte(`{"name":"rules1","behavior":"domain","format":"mrs","url":"https://example.com/rules1.mrs","proxy_group":"PROXY"}`)
	if rec := requestJSON(t, mux, http.MethodPost, "/api/rules", valid); rec.Code != http.StatusOK {
		t.Fatalf("POST valid rule failed: %d: %s", rec.Code, rec.Body.String())
	}
	before, _ := os.ReadFile(cfgPath)

	invalidPosts := []string{
		`{"name":"rules2","behavior":"classical","format":"mrs","url":"https://example.com/rules2.mrs","proxy_group":"PROXY"}`,
		`{"name":"rules2","behavior":"weird","format":"mrs","url":"https://example.com/rules2.mrs","proxy_group":"PROXY"}`,
		`{"name":"rules2","behavior":"domain","format":"mrs","proxy_group":"PROXY"}`,
	}
	for _, payload := range invalidPosts {
		if rec := requestJSON(t, mux, http.MethodPost, "/api/rules", []byte(payload)); rec.Code < 400 || rec.Code >= 500 {
			t.Fatalf("expected invalid POST to return 4xx, got %d: %s", rec.Code, rec.Body.String())
		}
		after, _ := os.ReadFile(cfgPath)
		if !bytes.Equal(before, after) {
			t.Fatalf("invalid rule POST changed the config file:\n%s", after)
		}
	}

	if rec := requestJSON(t, mux, http.MethodPut, "/api/rules", []byte(`{"name":"rules1","behavior":"classical"}`)); rec.Code < 400 || rec.Code >= 500 {
		t.Fatalf("expected merged classical+mrs PUT to return 4xx, got %d: %s", rec.Code, rec.Body.String())
	}
	after, _ := os.ReadFile(cfgPath)
	if !bytes.Equal(before, after) {
		t.Fatalf("invalid rule PUT changed the config file:\n%s", after)
	}
	if rec := requestJSON(t, mux, http.MethodPut, "/api/rules", []byte(`{"name":"rules1","url":"https://example.com/rules1-new.mrs"}`)); rec.Code != http.StatusOK {
		t.Fatalf("valid partial rule PUT failed: %d: %s", rec.Code, rec.Body.String())
	}
	saved, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(saved), "rules1-new.mrs") || !strings.Contains(string(saved), "format: mrs") {
		t.Fatalf("partial rule PUT did not preserve format:\n%s", saved)
	}
}

func TestProviderManualScenario(t *testing.T) {
	srv, mux, cfgPath, _ := setupTestServer(t)
	content := `# top comment
rule-providers:
  # rule comment
  rules1:
    type: http
    behavior: domain
    format: mrs
    url: https://example.com/rules1.mrs
    path: ./rules/rules1.mrs
    interval: 86400
    custom-rule-key: keep
proxy-providers:
  # proxy comment
  sub1:
    type: http
    url: https://example.com/sub.yaml
    path: ./proxy_providers/sub1.yaml
    interval: 3600
    override:
      udp: true
    health-check:
      enable: true
      expected-status: 204
      custom-key: keep
rules:
  - RULE-SET,rules1,PROXY
  - MATCH,DIRECT
`
	if err := os.WriteFile(cfgPath, []byte(content), 0600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if err := srv.editor.ReloadFromDisk(); err != nil {
		t.Fatalf("reload: %v", err)
	}

	if rec := requestJSON(t, mux, http.MethodPut, "/api/rules", []byte(`{"name":"rules1","url":"https://example.com/rules1-changed.mrs"}`)); rec.Code != http.StatusOK {
		t.Fatalf("rule partial PUT failed: %d: %s", rec.Code, rec.Body.String())
	}
	if rec := requestJSON(t, mux, http.MethodPut, "/api/proxy-providers", []byte(`{"old_name":"sub1","interval":7200}`)); rec.Code != http.StatusOK {
		t.Fatalf("proxy partial PUT failed: %d: %s", rec.Code, rec.Body.String())
	}

	local := localResponse(t, mux)
	for _, item := range local["proxy_providers"].([]interface{}) {
		provider := item.(map[string]interface{})
		if provider["name"] == "sub1" {
			if provider["interval"].(float64) != 7200 || provider["path"] != "./proxy_providers/sub1.yaml" {
				t.Fatalf("unexpected proxy provider after partial PUT: %+v", provider)
			}
			hc := provider["health_check"].(map[string]interface{})
			if hc["expected_status"] != "204" {
				t.Fatalf("expected_status was not readable after partial PUT: %+v", hc)
			}
		}
	}
	for _, item := range local["rule_providers"].([]interface{}) {
		provider := item.(map[string]interface{})
		if provider["name"] == "rules1" {
			if _, exposed := provider["url"]; exposed || provider["url_configured"] != true {
				t.Fatalf("rule provider source was not projected safely: %+v", provider)
			}
		}
	}

	saved, _ := os.ReadFile(cfgPath)
	for _, want := range []string{"# top comment", "# rule comment", "# proxy comment", "custom-rule-key: keep", "override:", "custom-key: keep", "expected-status: 204", "path: ./proxy_providers/sub1.yaml", "interval: 7200", "rules1-changed"} {
		if !strings.Contains(string(saved), want) {
			t.Errorf("manual scenario lost %q:\n%s", want, saved)
		}
	}

	before, _ := os.ReadFile(cfgPath)
	if rec := requestJSON(t, mux, http.MethodPut, "/api/proxy-providers", []byte(`{"old_name":"sub1","health_check":{"expected_status":"299-200"}}`)); rec.Code < 400 || rec.Code >= 500 {
		t.Fatalf("expected invalid expected_status to return 4xx, got %d: %s", rec.Code, rec.Body.String())
	}
	after, _ := os.ReadFile(cfgPath)
	if !bytes.Equal(before, after) {
		t.Fatalf("invalid request changed config bytes:\n%s", after)
	}
}
