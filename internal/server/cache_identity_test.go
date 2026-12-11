package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"miru/internal/catalog"
	"miru/internal/config"
)

const cacheIdentityConfig = `rules:
  - RULE-SET,alpha,DIRECT
  - MATCH,DIRECT
rule-providers:
  alpha:
    type: http
    behavior: domain
    format: mrs
    url: https://example.org/list?key=original
    path: ./rules/shared.mrs
  beta:
    type: file
    behavior: domain
    format: mrs
    path: ./rules/shared.mrs
`

func TestHTTPCacheIdentityTransitions(t *testing.T) {
	for _, tc := range []struct {
		field, value string
		rotate       bool
	}{
		{"url", "https://example.org/list?key=new", true},
		{"behavior", "ipcidr", true}, {"format", "text", true},
		{"url", "https://example.org/list?key=original", false}, {"format", "mrs", false},
		{"proxy_group", "REJECT", false},
	} {
		t.Run(tc.field+"="+tc.value, func(t *testing.T) {
			s, m, _, dir := newRuleCacheServer(t, cacheIdentityConfig, "", func() error { return nil })
			if err := os.WriteFile(filepath.Join(dir, "shared.mrs"), []byte("original bytes"), 0600); err != nil {
				t.Fatal(err)
			}
			b, _ := json.Marshal(map[string]string{"name": "alpha", tc.field: tc.value})
			w := requestJSON(t, m, http.MethodPut, "/api/rules", b)
			if w.Code != 200 {
				t.Fatal(w.Code, w.Body.String())
			}
			cur := s.editor.GetRuleProviderPath("alpha")
			if tc.rotate != (cur != "./rules/shared.mrs") {
				t.Fatalf("path rotation: field=%q path=%q want rotate=%v", tc.field, cur, tc.rotate)
			}
			if tc.rotate {
				k, err := s.ruleCacheKey(cur)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = os.Stat(filepath.Join(dir, k)); !os.IsNotExist(err) {
					t.Fatalf("candidate reused an existing file: %v", err)
				}
				if strings.Contains(cur, "original") || strings.Contains(cur, "key=") {
					t.Fatal("cache path disclosed source")
				}
			}
			if s.editor.GetRuleProviderPath("beta") != "./rules/shared.mrs" {
				t.Fatal("shared provider changed")
			}
			checkOriginalCache(t, dir)
		})
	}
}

func checkOriginalCache(t *testing.T, dir string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "shared.mrs"))
	if err != nil || string(b) != "original bytes" {
		t.Fatalf("original cache: %q, %v", b, err)
	}
}

func TestCacheIdentityRecoversBytesAfterFailedApply(t *testing.T) {
	s, m, cfg, dir := newRuleCacheServer(t, cacheIdentityConfig, "", nil)
	if err := os.WriteFile(filepath.Join(dir, "shared.mrs"), []byte("original bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	s.apply = func() error {
		calls++
		e, err := config.NewYAMLEditor(cfg)
		if err != nil {
			t.Fatal(err)
		}
		key, err := s.ruleCacheKey(e.GetRuleProviderPath("alpha"))
		if err != nil {
			t.Fatal(err)
		}
		if calls == 1 {
			if err := os.WriteFile(filepath.Join(dir, key), []byte("candidate bytes"), 0600); err != nil {
				t.Fatal(err)
			}
			return errors.New("fixture: failed candidate")
		}
		if key != "shared.mrs" {
			t.Fatalf("recovery used candidate path %q", key)
		}
		checkOriginalCache(t, dir)
		return nil
	}
	w := requestJSON(t, m, http.MethodPut, "/api/rules", []byte(`{"name":"alpha","url":"https://example.org/changed"}`))
	if w.Code != 502 || calls != 2 {
		t.Fatalf("failed apply: %d %q calls=%d", w.Code, w.Body.String(), calls)
	}
	restored, err := os.ReadFile(cfg)
	if err != nil || !bytes.Equal(restored, []byte(cacheIdentityConfig)) {
		t.Fatal("previous configuration was not restored byte-for-byte", err)
	}
	checkOriginalCache(t, dir)
}

func TestNewHTTPCacheDoesNotAdoptOccupiedPaths(t *testing.T) {
	for _, tc := range []struct {
		name, extra        string
		existing, explicit bool
	}{
		{"orphan", "", true, false},
		{"live reservation", strings.ReplaceAll(cacheIdentityConfig, "shared.mrs", "new.mrs"), false, false},
		{"explicit retained bytes", "", true, true},
		{"explicit shared reservation", strings.ReplaceAll(cacheIdentityConfig, "shared.mrs", "new.mrs"), false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := tc.extra
			if cfg == "" {
				cfg = "rules:\n  - MATCH,DIRECT\n"
			}
			s, m, configPath, dir := newRuleCacheServer(t, cfg, "", func() error { return nil })
			if tc.existing {
				if err := os.WriteFile(filepath.Join(dir, "new.mrs"), []byte("unowned"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			p := map[string]string{"name": "new", "proxy_group": "DIRECT", "url": "https://example.org/new"}
			if tc.explicit {
				p["path"] = "./rules/new.mrs"
			}
			b, _ := json.Marshal(p)
			w := requestJSON(t, m, http.MethodPost, "/api/rules", b)
			if tc.explicit {
				if w.Code != 409 {
					t.Fatalf("occupied explicit cache path accepted: %d: %s", w.Code, w.Body.String())
				}
				saved, err := os.ReadFile(configPath)
				if err != nil || string(saved) != cfg {
					t.Fatal("mutated refused configuration", err)
				}
			} else if w.Code != 200 || strings.HasSuffix(s.editor.GetRuleProviderPath("new"), "/new.mrs") {
				t.Fatalf("occupied cache path used: %d %s %q", w.Code, w.Body.String(), s.editor.GetRuleProviderPath("new"))
			}
			if tc.existing {
				data, err := os.ReadFile(filepath.Join(dir, "new.mrs"))
				if err != nil || string(data) != "unowned" {
					t.Fatal("modified old cache", err)
				}
			}
		})
	}
}

func TestCatalogCacheStatusRequiresExactSourceAndPath(t *testing.T) {
	s, m, cfg, dir := setupTestServer(t)
	original := strings.ReplaceAll(cacheIdentityConfig, "    path: ./rules/shared.mrs\n  beta:", "  beta:")
	if err := os.WriteFile(cfg, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "alpha.mrs"), []byte("abcd"), 0600); err != nil {
		t.Fatal(err)
	}
	url := "https://example.org/list?key=original"
	items := []catalog.GitHubFile{
		{Name: "alpha", Path: "alpha.mrs", URL: url, Format: "mrs", Behavior: "domain", Size: 4},
		{Name: "alpha", Path: "alpha.mrs", URL: url, Format: "text", Behavior: "domain", Size: 4},
		{Name: "alpha", Path: "alpha.mrs", URL: url + "/", Format: "mrs", Behavior: "domain"},
		{Name: "beta", Path: "beta.mrs", Format: "mrs", Behavior: "domain"},
	}
	s.catalog.SetFilesForTest(items)
	get := func() []struct {
		Registered, Applied, Downloaded bool
		Comparison                      string
	} {
		t.Helper()
		w := requestJSON(t, m, "GET", "/api/catalog", nil)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		var v struct {
			Items []struct {
				Registered, Applied, Downloaded bool
				Comparison                      string
			}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v.Items
	}
	a := get()
	if !a[0].Registered || !a[0].Applied || a[0].Downloaded || a[0].Comparison != "unknown" {
		t.Fatalf("missing path should not count: %+v", a)
	}
	for _, x := range a[1:] {
		if x.Registered || x.Applied || x.Downloaded {
			t.Fatalf("invalid source claimed: %+v", x)
		}
	}
	if err := os.WriteFile(cfg, []byte(strings.Replace(cacheIdentityConfig, "./rules/shared.mrs", "./rules/alpha.mrs", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	a = get()
	if !a[0].Downloaded || a[0].Comparison != "unknown" {
		t.Fatalf("identical size must mean comparison unknown: %+v", a[0])
	}
	items[0].Size = 6
	s.catalog.SetFilesForTest(items)
	a = get()
	if a[0].Comparison != "different" {
		t.Fatalf("known different raw length: %+v", a[0])
	}
	items[0].Size = 0
	s.catalog.SetFilesForTest(items)
	a = get()
	if a[0].Comparison != "unknown" {
		t.Fatalf("missing upstream size: %+v", a[0])
	}
}

func TestInstalledCacheFactsUseConfiguredConfinedPath(t *testing.T) {
	_, m, cfg, dir := setupTestServer(t)
	const fixture = `rules:
  - MATCH,DIRECT
rule-providers:
  with:
    type: http
    format: text
    behavior: domain
    url: https://example.org/current
    path: ./rules/nested/source.list
  none:
    type: http
    format: text
    behavior: domain
    url: https://example.org/none
  outside:
    type: http
    format: text
    behavior: domain
    url: https://example.org/outside
    path: ./rules/linked.txt
`
	if err := os.WriteFile(cfg, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	for f, b := range map[string]string{
		filepath.Join(dir, "nested", "source.list"): "registered file",
		filepath.Join(dir, "none.txt"):              "a same-name orphan",
		filepath.Join(filepath.Dir(cfg), "other"):   "private",
	} {
		if err := os.WriteFile(f, []byte(b), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(filepath.Dir(cfg), "other"), filepath.Join(dir, "linked.txt")); err != nil {
		t.Fatal(err)
	}
	w := requestJSON(t, m, "GET", "/api/local", nil)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var v struct {
		Providers []RuleProviderResponse `json:"rule_providers"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Providers) != 3 {
		t.Fatal(v)
	}
	for _, p := range v.Providers {
		if p.Name == "with" {
			if !p.CacheExists || p.CacheSize != int64(len("registered file")) {
				t.Fatalf("missing configured cache %+v", p)
			}
		} else if p.CacheExists {
			t.Fatalf("unowned/escaping path considered cached %+v", p)
		}
	}
}
func TestEffectiveReservationsIncludeOtherProviderTypes(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "ruleset")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "mixin.yaml")
	eff := filepath.Join(dir, "runtime.yaml")
	if err := os.WriteFile(p, []byte("nikki-rules: []\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(eff, []byte("rule-providers:\n  inherited:\n    path: ./ruleset/reserved.mrs\nproxy-providers:\n  legacy:\n    path: ./ruleset/proxy.yaml\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ed, err := config.NewModeEditor(p, "nikki")
	if err != nil {
		t.Fatal(err)
	}
	s := New(Config{Editor: ed, ConfigPath: p, EffectivePath: eff, RulesDir: root, Mode: "nikki"})
	if err := os.Symlink(".", filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"./ruleset/reserved.mrs", "./ruleset/alias/reserved.mrs", "./ruleset/proxy.yaml"} {
		if !errors.Is(s.cachePathFree(p), errCacheClaimed) {
			t.Fatalf("failed to reserve %q", p)
		}
	}
	if p, err := s.freshCachePath("text"); err != nil || !strings.HasPrefix(p, "./ruleset/miru-") || !strings.HasSuffix(p, ".txt") {
		t.Fatal(p, err)
	}
}

func TestImplicitYAMLIdentityMatchesCoreWithoutChangingCache(t *testing.T) {
	s, m, configPath, _ := setupTestServer(t)
	fixture := strings.Replace(cacheIdentityConfig, "    format: mrs\n", "", 1)
	if err := os.WriteFile(configPath, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	const u = "https://example.org/list?key=original"
	s.catalog.SetFilesForTest([]catalog.GitHubFile{
		{Name: "right", URL: u, Behavior: "domain", Format: "yaml"}, {Name: "wrong", URL: u, Behavior: "domain", Format: "mrs"},
	})
	var list struct{ Items []CatalogItemResponse }
	w := requestJSON(t, m, "GET", "/api/catalog", nil)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list.Items) != 2 || !list.Items[0].Registered || list.Items[1].Registered {
		t.Fatal("wrong catalog format mapping", list, err)
	}
	w = requestJSON(t, m, "POST", "/api/rules", []byte(`{"name":"alpha","url":"https://example.org/list?key=original","behavior":"domain","format":"mrs","proxy_group":"DIRECT"}`))
	if w.Code != 409 {
		t.Fatalf("implicitly YAML provider reused as MRS: %d %s", w.Code, w.Body.String())
	}
	w = requestJSON(t, m, "PUT", "/api/rules", []byte(`{"name":"alpha","format":"yaml"}`))
	if w.Code != 200 || s.editor.GetRuleProviderPath("alpha") != "./rules/shared.mrs" {
		t.Fatal("identical effective format rotated cache", w.Code, w.Body.String())
	}
	w = requestJSON(t, m, "PUT", "/api/rules", []byte(`{"name":"alpha","format":"mrs"}`))
	if w.Code != 200 || s.editor.GetRuleProviderPath("alpha") == "./rules/shared.mrs" || !strings.HasSuffix(s.editor.GetRuleProviderPath("alpha"), ".mrs") {
		t.Fatal("real format change failed to isolate cache", w.Code, w.Body.String())
	}
}
