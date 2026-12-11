package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const proxyPatchConfig = `# top comment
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

func newConfigEditor(t *testing.T, content string) (*YAMLEditor, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	editor, err := NewYAMLEditor(path)
	if err != nil {
		t.Fatalf("NewYAMLEditor: %v", err)
	}
	return editor, path
}

func readConfig(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	return string(data)
}

func TestValidateExpectedStatus(t *testing.T) {
	for _, value := range []string{"204", "200/204", "200-299", "100", "599", "200-299/300", ""} {
		if err := ValidateExpectedStatus(value); err != nil {
			t.Errorf("expected %q to be valid: %v", value, err)
		}
	}
	for _, value := range []string{"2xx", "0600", "600", "299-200", "200/", "/204", "200//204", "200-", "-200", "204.5"} {
		if err := ValidateExpectedStatus(value); err == nil {
			t.Errorf("expected %q to be rejected", value)
		}
	}
}

func TestDecodeProxyProviderPatchAcceptsNumericExpectedStatus(t *testing.T) {
	raw := map[string]json.RawMessage{
		"name":         json.RawMessage(`"sub"`),
		"health_check": json.RawMessage(`{"expected_status":204}`),
	}
	patch, err := DecodeProxyProviderPatch(raw)
	if err != nil {
		t.Fatalf("decode patch: %v", err)
	}
	if !patch.HealthCheck.ExpectedStatus.Present || patch.HealthCheck.ExpectedStatus.Value != "204" {
		t.Fatalf("expected numeric status normalized to string, got %+v", patch.HealthCheck.ExpectedStatus)
	}

	raw["health_check"] = json.RawMessage(`{"expected_status":"2xx"}`)
	if _, err := DecodeProxyProviderPatch(raw); err == nil {
		t.Fatal("expected invalid expected_status to be rejected during decoding")
	}
}

func TestGetProxyProvidersReadsLegacyNumericStatus(t *testing.T) {
	editor, _ := newConfigEditor(t, proxyPatchConfig)
	providers := editor.GetProxyProviders()
	if len(providers) != 1 || providers[0].Name != "sub1" {
		t.Fatalf("expected sub1 to be readable, got %+v", providers)
	}
	if providers[0].HealthCheck == nil || providers[0].HealthCheck.ExpectedStatus != "204" {
		t.Fatalf("expected numeric status as string, got %+v", providers[0].HealthCheck)
	}
}

func TestProxyProviderPatchPreservesYAMLAndNumericStatus(t *testing.T) {
	editor, path := newConfigEditor(t, proxyPatchConfig)
	err := editor.PatchProxyProvider("sub1", ProxyProviderPatch{
		Interval: IntPatch{Present: true, Value: 7200},
	})
	if err != nil {
		t.Fatalf("patch provider: %v", err)
	}
	if err := editor.Save(); err != nil {
		t.Fatalf("save: %v", err)
	}
	saved := readConfig(t, path)
	for _, want := range []string{"# top comment", "# provider comment", "override:", "header:", "dialer-proxy:", "payload:", "size-limit:", "interval: 7200", "expected-status: 204"} {
		if !strings.Contains(saved, want) {
			t.Errorf("saved YAML lost %q:\n%s", want, saved)
		}
	}
	if strings.Contains(saved, `expected-status: "204"`) {
		t.Errorf("untouched numeric status was rewritten as a string:\n%s", saved)
	}
}

func TestHealthCheckPatchPresence(t *testing.T) {
	t.Run("empty expected status clears only that key", func(t *testing.T) {
		editor, path := newConfigEditor(t, proxyPatchConfig)
		err := editor.PatchProxyProvider("sub1", ProxyProviderPatch{
			HealthCheck: HealthCheckPatch{Present: true, ExpectedStatus: StringPatch{Present: true, Value: ""}},
		})
		if err != nil {
			t.Fatalf("patch health check: %v", err)
		}
		if err := editor.Save(); err != nil {
			t.Fatalf("save: %v", err)
		}
		saved := readConfig(t, path)
		if strings.Contains(saved, "expected-status:") {
			t.Errorf("expected-status was not removed:\n%s", saved)
		}
		for _, want := range []string{"enable: true", "custom-key: keep", "interval: 300"} {
			if !strings.Contains(saved, want) {
				t.Errorf("health check field %q was lost:\n%s", want, saved)
			}
		}
	})

	t.Run("null keeps the block", func(t *testing.T) {
		editor, path := newConfigEditor(t, proxyPatchConfig)
		err := editor.PatchProxyProvider("sub1", ProxyProviderPatch{
			HealthCheck: HealthCheckPatch{Present: true, Null: true},
		})
		if err != nil {
			t.Fatalf("patch health check: %v", err)
		}
		if err := editor.Save(); err != nil {
			t.Fatalf("save: %v", err)
		}
		saved := readConfig(t, path)
		for _, want := range []string{"health-check:", "expected-status: 204", "custom-key: keep"} {
			if !strings.Contains(saved, want) {
				t.Errorf("health check field %q was lost:\n%s", want, saved)
			}
		}
	})

	t.Run("explicit value becomes a string and keeps unknown keys", func(t *testing.T) {
		editor, path := newConfigEditor(t, proxyPatchConfig)
		err := editor.PatchProxyProvider("sub1", ProxyProviderPatch{
			HealthCheck: HealthCheckPatch{Present: true, ExpectedStatus: StringPatch{Present: true, Value: "204"}},
		})
		if err != nil {
			t.Fatalf("patch health check: %v", err)
		}
		if err := editor.Save(); err != nil {
			t.Fatalf("save: %v", err)
		}
		saved := readConfig(t, path)
		if !strings.Contains(saved, `expected-status: "204"`) {
			t.Errorf("expected explicit status as quoted string:\n%s", saved)
		}
		if !strings.Contains(saved, "custom-key: keep") {
			t.Errorf("unknown health check key was lost:\n%s", saved)
		}
	})
}

func TestProxyProviderPresenceSemantics(t *testing.T) {
	editor, path := newConfigEditor(t, proxyPatchConfig)
	err := editor.PatchProxyProvider("sub1", ProxyProviderPatch{
		Filter: StringPatch{Present: true, Value: "HK|SG"},
		Proxy:  StringPatch{Present: true, Value: "DIRECT"},
	})
	if err != nil {
		t.Fatalf("set optional fields: %v", err)
	}
	err = editor.PatchProxyProvider("sub1", ProxyProviderPatch{
		Filter:        StringPatch{Present: true, Value: ""},
		Path:          StringPatch{Present: true, Value: ""},
		URL:           StringPatch{Present: true, Value: ""},
		Type:          StringPatch{Present: true, Value: ""},
		ExcludeFilter: StringPatch{Present: true, Null: true},
		HealthCheck:   HealthCheckPatch{Present: true, URL: StringPatch{Present: true, Value: ""}},
	})
	if err != nil {
		t.Fatalf("clear listed fields: %v", err)
	}
	if err := editor.Save(); err != nil {
		t.Fatalf("save: %v", err)
	}
	saved := readConfig(t, path)
	if strings.Contains(saved, "filter:") {
		t.Errorf("explicit empty filter was not cleared:\n%s", saved)
	}
	if !strings.Contains(saved, "url: https://example.com/sub.yaml") &&
		!strings.Contains(saved, `url: "https://example.com/sub.yaml"`) {
		t.Errorf("empty url changed the existing value:\n%s", saved)
	}
	if !strings.Contains(saved, "path: ./proxy_providers/sub1.yaml") {
		t.Errorf("empty path changed the existing value:\n%s", saved)
	}
	if !strings.Contains(saved, "proxy: DIRECT") {
		t.Errorf("null proxy removed the existing value:\n%s", saved)
	}
	if !strings.Contains(saved, "url: http://cp.cloudflare.com/generate_204") {
		t.Errorf("empty health check URL changed the existing value:\n%s", saved)
	}

	err = editor.PatchProxyProvider("sub1", ProxyProviderPatch{
		Proxy: StringPatch{Present: true, Value: ""},
	})
	if err != nil {
		t.Fatalf("clear proxy: %v", err)
	}
	if err := editor.Save(); err != nil {
		t.Fatalf("save: %v", err)
	}
	saved = readConfig(t, path)
	if strings.Contains(saved, "\n    proxy:") {
		t.Errorf("explicit empty proxy was not cleared:\n%s", saved)
	}
	providers := editor.GetProxyProviders()
	if len(providers) != 1 || providers[0].Filter != "" || providers[0].Path != "./proxy_providers/sub1.yaml" || providers[0].URL != "https://example.com/sub.yaml" {
		t.Fatalf("unexpected provider after presence patch: %+v", providers)
	}
	if err := editor.PatchProxyProvider("sub1", ProxyProviderPatch{
		Type: StringPatch{Present: true, Value: "socks"},
	}); err == nil {
		t.Fatal("expected invalid type to be rejected")
	}
	if provider := editor.GetProxyProviders()[0]; provider.Type != "http" {
		t.Fatalf("invalid patch mutated provider type: %+v", provider)
	}
}

func TestRuleProviderPatchAddsAndPreservesFields(t *testing.T) {
	editor, path := newConfigEditor(t, `# top comment
rule-providers:
  # legacy comment
  legacy:
    type: http
    behavior: domain
    path: ./rules/legacy.mrs
    interval: 86400
`)
	err := editor.PatchRuleProvider("legacy", RuleProviderPatch{
		URL:    StringPatch{Present: true, Value: "https://example.com/legacy.txt"},
		Format: StringPatch{Present: true, Value: "text"},
	})
	if err != nil {
		t.Fatalf("patch rule provider: %v", err)
	}
	if err := editor.Save(); err != nil {
		t.Fatalf("save: %v", err)
	}
	saved := readConfig(t, path)
	for _, want := range []string{"# top comment", "# legacy comment", "url: https://example.com/legacy.txt", "format: text", "behavior: domain", "path: ./rules/legacy.mrs"} {
		if !strings.Contains(saved, want) {
			t.Errorf("saved YAML lost %q:\n%s", want, saved)
		}
	}

	err = editor.PatchRuleProvider("legacy", RuleProviderPatch{
		Behavior: StringPatch{Present: true, Value: "ipcidr"},
	})
	if err != nil {
		t.Fatalf("partial rule patch: %v", err)
	}
	provider := editor.GetRuleProviders()[0]
	if provider.Behavior != "ipcidr" || provider.Format != "text" || provider.URL != "https://example.com/legacy.txt" {
		t.Fatalf("partial patch lost fields: %+v", provider)
	}
}

func TestRuleProviderPatchValidatesMergedRecord(t *testing.T) {
	editor, path := newConfigEditor(t, `rule-providers:
  rules:
    type: http
    behavior: domain
    format: mrs
    url: https://example.com/rules.mrs
    path: ./rules/rules.mrs
`)
	before := readConfig(t, path)
	err := editor.PatchRuleProvider("rules", RuleProviderPatch{
		Behavior: StringPatch{Present: true, Value: "classical"},
	})
	if err == nil {
		t.Fatal("expected merged classical+mrs to be rejected")
	}
	if after := readConfig(t, path); after != before {
		t.Fatalf("invalid patch changed the file:\n%s", after)
	}
	if provider := editor.GetRuleProviders()[0]; provider.Behavior != "domain" || provider.Format != "mrs" {
		t.Fatalf("invalid patch mutated provider: %+v", provider)
	}
}

func TestProxyProviderPatchValidatesMergedRecord(t *testing.T) {
	editor, _ := newConfigEditor(t, `proxy-providers:
  local:
    type: file
    path: ./proxy_providers/local.yaml
`)
	err := editor.PatchProxyProvider("local", ProxyProviderPatch{
		Type: StringPatch{Present: true, Value: "http"},
	})
	if err == nil {
		t.Fatal("expected http without URL to be rejected after merge")
	}
	if provider := editor.GetProxyProviders()[0]; provider.Type != "file" || provider.URL != "" {
		t.Fatalf("invalid patch mutated provider: %+v", provider)
	}
	err = editor.PatchProxyProvider("local", ProxyProviderPatch{
		Type: StringPatch{Present: true, Value: "http"},
		URL:  StringPatch{Present: true, Value: "https://example.com/local.yaml"},
	})
	if err != nil {
		t.Fatalf("valid merged patch rejected: %v", err)
	}
	if provider := editor.GetProxyProviders()[0]; provider.Type != "http" || provider.URL != "https://example.com/local.yaml" {
		t.Fatalf("merged patch did not apply: %+v", provider)
	}
}

func TestProxyProviderRenameRejectsCollision(t *testing.T) {
	editor, path := newConfigEditor(t, `proxy-providers:
  alpha:
    type: http
    url: https://example.com/alpha.yaml
    path: ./proxy_providers/alpha.yaml
  beta:
    type: http
    url: https://example.com/beta.yaml
    path: ./proxy_providers/beta.yaml
`)
	for _, name := range []string{"beta", "BETA"} {
		err := editor.PatchProxyProvider("alpha", ProxyProviderPatch{
			Name: StringPatch{Present: true, Value: name},
		})
		if err == nil {
			t.Fatalf("expected rename to %q to be rejected", name)
		}
	}
	providers := editor.GetProxyProviders()
	if len(providers) != 2 || providers[0].Name != "alpha" || providers[1].Name != "beta" {
		t.Fatalf("collision attempt mutated providers: %+v", providers)
	}

	if err := editor.PatchProxyProvider("alpha", ProxyProviderPatch{
		Name: StringPatch{Present: true, Value: "gamma"},
	}); err != nil {
		t.Fatalf("rename to unused name: %v", err)
	}
	if err := editor.Save(); err != nil {
		t.Fatalf("save: %v", err)
	}
	saved := readConfig(t, path)
	for _, want := range []string{"gamma:", "beta:", "url: https://example.com/alpha.yaml"} {
		if !strings.Contains(saved, want) {
			t.Errorf("rename lost %q:\n%s", want, saved)
		}
	}
}

func TestSharedProviderValidationTable(t *testing.T) {
	proxyBase := ProxyProviderEntry{Name: "p", Type: "http", URL: "https://example.com/p.yaml", Interval: 3600}
	ruleBase := RuleProviderEntry{Name: "r", Type: "http", URL: "https://example.com/r.mrs", Behavior: "domain", Format: "mrs", Interval: 3600}

	for _, tc := range []struct {
		name  string
		proxy ProxyProviderEntry
		rule  RuleProviderEntry
		want  string
	}{
		{"empty name", ProxyProviderEntry{Type: "http", URL: "x"}, RuleProviderEntry{Type: "http", URL: "x"}, "empty"},
		{"path separator", withProxyName(proxyBase, "a/b"), withRuleName(ruleBase, "a/b"), "invalid path"},
		{"bad type", withProxyType(proxyBase, "socks"), withRuleType(ruleBase, "socks"), "type must be"},
		{"http without url", withProxyURL(proxyBase, ""), withRuleURL(ruleBase, ""), "URL is required"},
		{"negative interval", withProxyInterval(proxyBase, -1), withRuleInterval(ruleBase, -1), "interval cannot be negative"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proxyErr := ValidateProxyProvider(tc.proxy)
			if proxyErr == nil || !strings.Contains(proxyErr.Error(), tc.want) {
				t.Errorf("proxy validation error = %v, want containing %q", proxyErr, tc.want)
			}
			ruleErr := ValidateRuleProvider(tc.rule)
			if ruleErr == nil || !strings.Contains(ruleErr.Error(), tc.want) {
				t.Errorf("rule validation error = %v, want containing %q", ruleErr, tc.want)
			}
		})
	}
}

func withProxyName(entry ProxyProviderEntry, value string) ProxyProviderEntry {
	entry.Name = value
	return entry
}

func withProxyType(entry ProxyProviderEntry, value string) ProxyProviderEntry {
	entry.Type = value
	return entry
}

func withProxyURL(entry ProxyProviderEntry, value string) ProxyProviderEntry {
	entry.URL = value
	return entry
}

func withProxyInterval(entry ProxyProviderEntry, value int) ProxyProviderEntry {
	entry.Interval = value
	return entry
}

func withRuleName(entry RuleProviderEntry, value string) RuleProviderEntry {
	entry.Name = value
	return entry
}

func withRuleType(entry RuleProviderEntry, value string) RuleProviderEntry {
	entry.Type = value
	return entry
}

func withRuleURL(entry RuleProviderEntry, value string) RuleProviderEntry {
	entry.URL = value
	return entry
}

func withRuleInterval(entry RuleProviderEntry, value int) RuleProviderEntry {
	entry.Interval = value
	return entry
}
