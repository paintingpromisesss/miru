package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"miru/internal/config"
)

func newRuleCacheServer(t *testing.T, configText, rulesDir string, apply func() error) (*Server, *http.ServeMux, string, string) {
	t.Helper()
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")
	if rulesDir == "" {
		rulesDir = filepath.Join(dir, "rules")
	}
	if err := os.MkdirAll(rulesDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte(configText), 0600); err != nil {
		t.Fatal(err)
	}
	editor, err := config.NewYAMLEditor(configPath)
	if err != nil {
		t.Fatal(err)
	}
	s := New(Config{Editor: editor, ConfigPath: configPath, RulesDir: rulesDir, Apply: apply})
	mux := http.NewServeMux()
	registerCurrentClientRoutes(s, mux)
	return s, mux, configPath, rulesDir
}

func TestRuleCachePathMappings(t *testing.T) {
	dir := t.TempDir()
	rulesDir := filepath.Join(dir, "rules")
	if err := os.MkdirAll(rulesDir, 0700); err != nil {
		t.Fatal(err)
	}

	checkKey := func(t *testing.T, s *Server, path, want string, wantErr bool) {
		t.Helper()
		got, err := s.ruleCacheKey(path)
		if (err != nil) != wantErr || (!wantErr && got != want) {
			t.Fatalf("ruleCacheKey(%q) = %q, %v; want %q, error=%v", path, got, err, want, wantErr)
		}
	}

	t.Run("standalone", func(t *testing.T) {
		s := &Server{mode: "standalone", configPath: filepath.Join(dir, "config.yaml"), rulesDir: rulesDir}
		checkKey(t, s, "./rules/foo.mrs", "foo.mrs", false)
		checkKey(t, s, "rules/foo.mrs", "foo.mrs", false)
		checkKey(t, s, filepath.Join(rulesDir, "sub", "foo.mrs"), filepath.Join("sub", "foo.mrs"), false)
		checkKey(t, s, "../foo.mrs", "", true)
		checkKey(t, s, `rules\foo.mrs`, "", true)
		checkKey(t, s, "rules/../foo.mrs", "", true)
		checkKey(t, s, "", "", true)
		if got, err := s.defaultRuleCachePath("foo.mrs"); err != nil || got != "./rules/foo.mrs" {
			t.Fatalf("defaultRuleCachePath = %q, %v", got, err)
		}
	})

	t.Run("nikki", func(t *testing.T) {
		s := &Server{
			mode:          "nikki",
			configPath:    filepath.Join(dir, "mixin.yaml"),
			effectivePath: filepath.Join(dir, "runtime.yaml"),
			rulesDir:      filepath.Join(dir, "ruleset"),
		}
		checkKey(t, s, "./ruleset/foo.mrs", "foo.mrs", false)
		checkKey(t, s, "./rules/foo.mrs", "", true)
		if got, err := s.defaultRuleCachePath("foo.mrs"); err != nil || got != "./ruleset/foo.mrs" {
			t.Fatalf("defaultRuleCachePath = %q, %v", got, err)
		}
	})

	t.Run("custom rules dir", func(t *testing.T) {
		custom := t.TempDir()
		s := &Server{mode: "standalone", configPath: filepath.Join(dir, "config.yaml"), rulesDir: custom}
		checkKey(t, s, "./rules/foo.mrs", "", true)
		checkKey(t, s, filepath.Join(custom, "foo.mrs"), "foo.mrs", false)
		checkKey(t, s, filepath.Join(dir, "rules", "foo.mrs"), "", true)
		if got, err := s.defaultRuleCachePath("foo.mrs"); err != nil || got != filepath.Join(custom, "foo.mrs") {
			t.Fatalf("defaultRuleCachePath = %q, %v", got, err)
		}
	})
}

func TestRootedRuleCacheFixtures(t *testing.T) {
	root := t.TempDir()
	rulesDir := filepath.Join(root, "rules")
	if err := os.MkdirAll(filepath.Join(rulesDir, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(rulesDir, "folder"), 0700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "secret.mrs")
	if err := os.WriteFile(outside, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rulesDir, "allowed.mrs"), []byte("allowed"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(rulesDir, "escape.mrs")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(rulesDir, "missing.mrs"), filepath.Join(rulesDir, "dangling.mrs")); err != nil {
		t.Fatal(err)
	}

	s := &Server{mode: "standalone", configPath: filepath.Join(root, "config.yaml"), rulesDir: rulesDir}
	for _, tc := range []struct {
		name string
		path string
		ok   bool
	}{
		{"existing regular file", "./rules/allowed.mrs", true},
		{"missing leaf below allowed parent", "./rules/sub/new.mrs", true},
		{"missing parent", "./rules/nodir/new.mrs", false},
		{"absolute outside root", outside, false},
		{"escaping symlink", "./rules/escape.mrs", false},
		{"dangling symlink", "./rules/dangling.mrs", false},
		{"directory", "./rules/folder", false},
		{"parent traversal", "./rules/../secret.mrs", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := s.validateRuleCachePath(tc.path)
			if (err == nil) != tc.ok {
				t.Fatalf("validateRuleCachePath(%q) = %v; want ok=%v", tc.path, err, tc.ok)
			}
		})
	}

	if b, err := s.readConfiguredRuleCache("./rules/allowed.mrs"); err != nil || string(b) != "allowed" {
		t.Fatalf("readConfiguredRuleCache = %q, %v", b, err)
	}
	if b, err := s.readRuleCache("allowed.mrs"); err != nil || string(b) != "allowed" {
		t.Fatalf("readRuleCache = %q, %v", b, err)
	}
	for _, path := range []string{"./rules/escape.mrs", outside} {
		if _, err := s.readConfiguredRuleCache(path); err == nil {
			t.Fatalf("readConfiguredRuleCache(%q) accepted refused path", path)
		}
	}
	for _, key := range []string{"..", "../secret.mrs", "folder"} {
		if _, err := s.readRuleCache(key); err == nil {
			t.Fatalf("readRuleCache(%q) accepted refused key", key)
		}
	}

	if err := s.removeRuleCacheKey("../secret.mrs"); err == nil {
		t.Fatal("removeRuleCacheKey accepted traversal key")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("outside fixture was removed: %v", err)
	}
	if err := s.removeRuleCacheKey("allowed.mrs"); err != nil {
		t.Fatalf("removeRuleCacheKey: %v", err)
	}
	if _, err := os.Stat(filepath.Join(rulesDir, "allowed.mrs")); !os.IsNotExist(err) {
		t.Fatalf("allowed cache remains: %v", err)
	}
}

func TestRuleCacheDeletionAfterApply(t *testing.T) {
	const singleHTTP = `rules:
  - RULE-SET,alpha,PROXY
  - MATCH,DIRECT
rule-providers:
  alpha:
    type: http
    behavior: domain
    format: mrs
    url: https://example.invalid/alpha.mrs
    path: ./rules/alpha.mrs
`

	t.Run("unshared HTTP cache is removed after apply", func(t *testing.T) {
		_, mux, _, rulesDir := newRuleCacheServer(t, singleHTTP, "", func() error { return nil })
		cache := filepath.Join(rulesDir, "alpha.mrs")
		if err := os.WriteFile(cache, []byte("cache"), 0600); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/rules?name=alpha&delete_file=true", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("DELETE returned %d: %s", rec.Code, rec.Body.String())
		}
		if _, err := os.Stat(cache); !os.IsNotExist(err) {
			t.Fatalf("unshared cache remains: %v", err)
		}
		if !strings.Contains(rec.Body.String(), "queued for removal") {
			t.Fatalf("unexpected response: %s", rec.Body.String())
		}
	})

	t.Run("failed apply retains cache", func(t *testing.T) {
		calls := 0
		apply := func() error {
			calls++
			if calls == 1 {
				return errors.New("apply failed")
			}
			return nil
		}
		_, mux, _, rulesDir := newRuleCacheServer(t, singleHTTP, "", apply)
		cache := filepath.Join(rulesDir, "alpha.mrs")
		if err := os.WriteFile(cache, []byte("cache"), 0600); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/rules?name=alpha&delete_file=true", nil))
		if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "previous configuration restored") {
			t.Fatalf("DELETE returned %d: %s", rec.Code, rec.Body.String())
		}
		if _, err := os.Stat(cache); err != nil {
			t.Fatalf("cache was removed before successful apply: %v", err)
		}
	})

	t.Run("file provider cache is retained", func(t *testing.T) {
		const fileProvider = `rules:
  - RULE-SET,local,PROXY
  - MATCH,DIRECT
rule-providers:
  local:
    type: file
    behavior: domain
    format: mrs
    path: ./rules/local.mrs
`
		_, mux, _, rulesDir := newRuleCacheServer(t, fileProvider, "", func() error { return nil })
		cache := filepath.Join(rulesDir, "local.mrs")
		if err := os.WriteFile(cache, []byte("source"), 0600); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/rules?name=local&delete_file=true", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("DELETE returned %d: %s", rec.Code, rec.Body.String())
		}
		if _, err := os.Stat(cache); err != nil {
			t.Fatalf("file provider source was removed: %v", err)
		}
		if !strings.Contains(rec.Body.String(), "cache retained") {
			t.Fatalf("unexpected response: %s", rec.Body.String())
		}
	})

	t.Run("shared path cache is retained", func(t *testing.T) {
		const sharedPath = `rules:
  - RULE-SET,alpha,PROXY
  - RULE-SET,beta,PROXY
  - MATCH,DIRECT
rule-providers:
  alpha:
    type: http
    behavior: domain
    format: mrs
    url: https://example.invalid/alpha.mrs
    path: ./rules/shared.mrs
  beta:
    type: http
    behavior: domain
    format: mrs
    url: https://example.invalid/beta.mrs
    path: ./rules/shared.mrs
`
		_, mux, _, rulesDir := newRuleCacheServer(t, sharedPath, "", func() error { return nil })
		cache := filepath.Join(rulesDir, "shared.mrs")
		if err := os.WriteFile(cache, []byte("cache"), 0600); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/rules?name=alpha&delete_file=true", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("DELETE returned %d: %s", rec.Code, rec.Body.String())
		}
		if _, err := os.Stat(cache); err != nil {
			t.Fatalf("shared cache was removed: %v", err)
		}
		if !strings.Contains(rec.Body.String(), "cache retained") {
			t.Fatalf("unexpected response: %s", rec.Body.String())
		}
	})

	t.Run("shared inode cache is retained", func(t *testing.T) {
		const sharedInode = `rules:
  - RULE-SET,alpha,PROXY
  - RULE-SET,beta,PROXY
  - MATCH,DIRECT
rule-providers:
  alpha:
    type: http
    behavior: domain
    format: mrs
    url: https://example.invalid/alpha.mrs
    path: ./rules/alpha.mrs
  beta:
    type: http
    behavior: domain
    format: mrs
    url: https://example.invalid/beta.mrs
    path: ./rules/beta.mrs
`
		_, mux, _, rulesDir := newRuleCacheServer(t, sharedInode, "", func() error { return nil })
		alpha := filepath.Join(rulesDir, "alpha.mrs")
		beta := filepath.Join(rulesDir, "beta.mrs")
		if err := os.WriteFile(alpha, []byte("cache"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Link(alpha, beta); err != nil {
			t.Skipf("hardlinks unavailable: %v", err)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/rules?name=alpha&delete_file=true", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("DELETE returned %d: %s", rec.Code, rec.Body.String())
		}
		for _, cache := range []string{alpha, beta} {
			if _, err := os.Stat(cache); err != nil {
				t.Fatalf("shared inode cache %s was removed: %v", filepath.Base(cache), err)
			}
		}
	})

	t.Run("custom rules dir removes rooted cache", func(t *testing.T) {
		custom := t.TempDir()
		cfg := fmt.Sprintf(`rules:
  - RULE-SET,alpha,PROXY
  - MATCH,DIRECT
rule-providers:
  alpha:
    type: http
    behavior: domain
    format: mrs
    url: https://example.invalid/alpha.mrs
    path: %s
`, filepath.Join(custom, "alpha.mrs"))
		_, mux, _, _ := newRuleCacheServer(t, cfg, custom, func() error { return nil })
		cache := filepath.Join(custom, "alpha.mrs")
		if err := os.WriteFile(cache, []byte("cache"), 0600); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/rules?name=alpha&delete_file=true", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("DELETE returned %d: %s", rec.Code, rec.Body.String())
		}
		if _, err := os.Stat(cache); !os.IsNotExist(err) {
			t.Fatalf("custom-root cache remains: %v", err)
		}
	})
}
