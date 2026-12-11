package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
)

const providerSecretYAML = `
secret: controller-dummy-secret
proxy-groups:
  - name: PROXY
    type: select
    proxies:
      - DIRECT
rule-providers:
  rules1:
    type: http
    behavior: domain
    format: mrs
    url: "https://example.com/rules/rules1.mrs?token=rule-query-dummy"
    path: ./rules/rules1.mrs
    interval: 86400
    custom-rule-key: keep
proxy-providers:
  sub1:
    type: http
    url: "https://example.com/sub.yaml?token=proxy-query-dummy"
    path: ./proxy_providers/sub1.yaml
    interval: 3600
    header:
      Authorization:
        - "Bearer header-dummy-secret"
    override:
      udp: true
    health-check:
      enable: true
      url: "https://example.com/check?token=health-query-dummy"
      interval: 300
      expected-status: 204
      custom-key: keep
rules:
  - RULE-SET,rules1,PROXY
  - MATCH,DIRECT
`

func TestProviderReadsHideSourcesAndPartialEditsPreserveThem(t *testing.T) {
	srv, mux, cfgPath, _ := setupTestServer(t)
	if err := os.WriteFile(cfgPath, []byte(providerSecretYAML), 0600); err != nil {
		t.Fatal(err)
	}
	if err := srv.editor.ReloadFromDisk(); err != nil {
		t.Fatal(err)
	}
	srv.mihomoAPI = "http://controller-user:controller-dummy-secret@127.0.0.1:1/private?token=controller-query-secret"
	srv.mihomoSecret = "controller-dummy-secret"

	rec := requestJSON(t, mux, http.MethodGet, "/api/local", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/local returned %d: %s", rec.Code, rec.Body.String())
	}
	assertNoSecrets(t, rec.Body.Bytes())

	var local struct {
		RuleProviders  []map[string]any `json:"rule_providers"`
		ProxyProviders []map[string]any `json:"proxy_providers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &local); err != nil {
		t.Fatal(err)
	}
	if len(local.RuleProviders) != 1 || len(local.ProxyProviders) != 1 {
		t.Fatalf("unexpected provider projection: %+v", local)
	}
	rule := local.RuleProviders[0]
	if _, exposed := rule["url"]; exposed || rule["url_configured"] != true {
		t.Fatalf("rule provider source was not projected safely: %+v", rule)
	}
	proxy := local.ProxyProviders[0]
	if _, exposed := proxy["url"]; exposed || proxy["url_configured"] != true {
		t.Fatalf("proxy provider source was not projected safely: %+v", proxy)
	}
	health, _ := proxy["health_check"].(map[string]any)
	if _, exposed := health["url"]; exposed || health["url_configured"] != true {
		t.Fatalf("health-check source was not projected safely: %+v", health)
	}

	if rec := requestJSON(t, mux, http.MethodPut, "/api/proxy-providers", []byte(`{"old_name":"sub1","interval":7200}`)); rec.Code != http.StatusOK {
		t.Fatalf("partial proxy edit failed: %d: %s", rec.Code, rec.Body.String())
	}
	if rec := requestJSON(t, mux, http.MethodPut, "/api/rules", []byte(`{"name":"rules1","behavior":"ipcidr"}`)); rec.Code != http.StatusOK {
		t.Fatalf("partial rule edit failed: %d: %s", rec.Code, rec.Body.String())
	}
	saved, _ := os.ReadFile(cfgPath)
	for _, want := range []string{"token=rule-query-dummy", "token=proxy-query-dummy", "token=health-query-dummy", "Bearer header-dummy-secret", "custom-rule-key: keep", "custom-key: keep", "interval: 7200"} {
		if !bytes.Contains(saved, []byte(want)) {
			t.Fatalf("partial edit lost %q:\n%s", want, saved)
		}
	}
	// The secret stays stored but is not returned by reads.
	if body := requestJSON(t, mux, http.MethodGet, "/api/local", nil).Body.Bytes(); !bytes.Contains(saved, []byte("rule-query-dummy")) {
		t.Fatalf("stored source disappeared:\n%s", saved)
	} else {
		assertNoSecrets(t, body)
	}

	if rec := requestJSON(t, mux, http.MethodPut, "/api/rules", []byte(`{"name":"rules1","url":"https://example.com/rules/new.mrs?token=new-rule-dummy"}`)); rec.Code != http.StatusOK {
		t.Fatalf("explicit rule replacement failed: %d: %s", rec.Code, rec.Body.String())
	}
	if rec := requestJSON(t, mux, http.MethodPut, "/api/proxy-providers", []byte(`{"old_name":"sub1","url":"https://example.com/new.yaml?token=new-proxy-dummy"}`)); rec.Code != http.StatusOK {
		t.Fatalf("explicit proxy replacement failed: %d: %s", rec.Code, rec.Body.String())
	}
	saved, _ = os.ReadFile(cfgPath)
	for _, want := range []string{"token=new-rule-dummy", "token=new-proxy-dummy", "path: ./rules/rules1.mrs", "path: ./proxy_providers/sub1.yaml", "Bearer header-dummy-secret", "custom-rule-key: keep"} {
		if !bytes.Contains(saved, []byte(want)) {
			t.Fatalf("explicit replacement lost %q:\n%s", want, saved)
		}
	}
	rec = requestJSON(t, mux, http.MethodGet, "/api/local", nil)
	assertNoSecrets(t, rec.Body.Bytes())
}

func TestControllerStatusDoesNotExposeCredentials(t *testing.T) {
	srv, mux, _, _ := setupTestServer(t)
	srv.mihomoAPI = "http://controller-user:controller-dummy-secret@127.0.0.1:1/private?token=controller-query-secret"
	srv.mihomoSecret = "controller-dummy-secret"

	rec := requestJSON(t, mux, http.MethodGet, "/api/mihomo/status", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/mihomo/status returned %d: %s", rec.Code, rec.Body.String())
	}
	assertNoSecrets(t, rec.Body.Bytes())
	var status MihomoStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.API != "http://127.0.0.1:1" {
		t.Fatalf("controller API was not reduced to its authority: %q", status.API)
	}
}

func TestApplyErrorsDoNotEchoSources(t *testing.T) {
	srv, mux, _, _ := setupTestServer(t)
	srv.apply = func() error { return errors.New("apply-dummy-secret") }

	rec := requestJSON(t, mux, http.MethodPost, "/api/proxy-providers", []byte(`{"name":"leaky","type":"http","url":"https://example.com/leaky.yaml?token=apply-dummy-secret"}`))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("failed apply returned %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "apply-dummy-secret") || strings.Contains(rec.Body.String(), "leaky.yaml") {
		t.Fatalf("apply response exposed source data: %s", rec.Body.String())
	}
}

func assertNoSecrets(t *testing.T, body []byte) {
	t.Helper()
	for _, secret := range []string{
		"rule-query-dummy",
		"proxy-query-dummy",
		"health-query-dummy",
		"new-rule-dummy",
		"new-proxy-dummy",
		"header-dummy-secret",
		"controller-dummy-secret",
		"controller-query-secret",
		"controller-user",
	} {
		if bytes.Contains(body, []byte(secret)) {
			t.Fatalf("response or file exposed %q: %s", secret, body)
		}
	}
}
