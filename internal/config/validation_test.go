package config

import (
	"strings"
	"testing"
)

func TestProviderURLsUsePublicEndpointPolicy(t *testing.T) {
	rule := RuleProviderEntry{Name: "rules", Type: "http", Behavior: "domain", Format: "mrs", URL: "https://example.com/rules.mrs"}
	proxy := ProxyProviderEntry{Name: "sub", Type: "http", URL: "https://example.com/sub.yaml"}

	for _, raw := range []string{
		"https://user:pass@example.com/rules.mrs",
		"https://example.com/rules.mrs#fragment",
		"http://127.0.0.1/rules.mrs",
		"http://10.0.0.1/rules.mrs",
		"http://[::1]/rules.mrs",
		"ftp://example.com/rules.mrs",
	} {
		r := rule
		r.URL = raw
		if err := ValidateRuleProvider(r); err == nil {
			t.Errorf("rule provider accepted %q", raw)
		}
		p := proxy
		p.URL = raw
		if err := ValidateProxyProvider(p); err == nil {
			t.Errorf("proxy provider accepted %q", raw)
		}
	}

	local := RuleProviderEntry{Name: "local", Type: "file", Behavior: "domain", Format: "mrs", Path: "./rules/local.mrs"}
	if err := ValidateRuleProvider(local); err != nil {
		t.Fatalf("file rule provider refused: %v", err)
	}
}

func TestHealthCheckURLUsesPublicEndpointPolicyWhenEnabled(t *testing.T) {
	proxy := ProxyProviderEntry{
		Name: "sub", Type: "http", URL: "https://example.com/sub.yaml",
		HealthCheck: &HealthCheckConfig{Enable: true, URL: "http://127.0.0.1/check"},
	}
	if err := ValidateProxyProvider(proxy); err == nil {
		t.Fatal("enabled private health-check URL was accepted")
	}

	proxy.HealthCheck.URL = "http://cp.cloudflare.com/generate_204"
	if err := ValidateProxyProvider(proxy); err != nil {
		t.Fatalf("public health-check URL refused: %v", err)
	}
}

func TestProviderPatchRejectsUnsafeSourceWithoutChangingConfig(t *testing.T) {
	editor, path := newConfigEditor(t, `rule-providers:
  rules:
    type: http
    behavior: domain
    format: mrs
    url: https://example.com/rules.mrs
    path: ./rules/rules.mrs
proxy-providers:
  sub:
    type: http
    url: https://example.com/sub.yaml
    path: ./proxy_providers/sub.yaml
    health-check:
      enable: true
      url: http://cp.cloudflare.com/generate_204
`)
	before := readConfig(t, path)

	err := editor.PatchRuleProvider("rules", RuleProviderPatch{
		URL: StringPatch{Present: true, Value: "http://10.0.0.1/rules.mrs"},
	})
	if err == nil || !strings.Contains(err.Error(), "public") {
		t.Fatalf("expected private rule URL to be refused, got %v", err)
	}
	err = editor.PatchProxyProvider("sub", ProxyProviderPatch{
		HealthCheck: HealthCheckPatch{
			Present: true,
			URL:     StringPatch{Present: true, Value: "http://127.0.0.1/check"},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "public") {
		t.Fatalf("expected private health-check URL to be refused, got %v", err)
	}
	if after := readConfig(t, path); after != before {
		t.Fatalf("refused patch changed the config:\n%s", after)
	}
}
