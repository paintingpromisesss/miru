package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"miru/internal/config"
)

func stubNikkiSettings(t *testing.T, output string, readable bool) {
	t.Helper()
	dir := t.TempDir()
	const executable = `#!/bin/sh
[ "$1" = "-e" ] || exit 2
if [ "$MIRU_TEST_UCI_READABLE" != 1 ]; then
	printf '%s' "$MIRU_TEST_UCI_SETTINGS" >&2
	exit 1
fi
printf '%s' "$MIRU_TEST_UCI_SETTINGS"
`
	if err := os.WriteFile(filepath.Join(dir, "ucode"), []byte(executable), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("MIRU_TEST_UCI_SETTINGS", output)
	if readable {
		t.Setenv("MIRU_TEST_UCI_READABLE", "1")
	} else {
		t.Setenv("MIRU_TEST_UCI_READABLE", "0")
	}
}

func TestNikkiPreflight(t *testing.T) {
	const sensitive = "private-value"
	for _, tc := range []struct {
		name, mode, output, reject string
	}{
		{"core only", "nikki", `["yes","1",null]`, "nikki.config.core_only"},
		{"mixin disabled", "nikki", `[null,"0",null]`, "nikki.mixin.mixin_file_content"},
		{"mixin absent", "nikki", `[null,null,null]`, "nikki.mixin.mixin_file_content"},
		{"generated rules", "nikki", `[null,"1","1"]`, "nikki.mixin.rule"},
		{"invalid value", "nikki", `[null,"` + sensitive + `",null]`, "invalid value for nikki.mixin.mixin_file_content"},
		{"invalid type", "nikki", `[null,"1",["0"]]`, "invalid value for nikki.mixin.rule"},
		{"unreadable", "nikki", "", "cannot read UCI"},
		{"compatible defaults", "nikki", `[null,"1",null]`, ""},
		{"compatible explicit settings", "nikki", `["off","enabled","0"]`, ""},
		{"standalone", "standalone", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.output == "" {
				stubNikkiSettings(t, sensitive, false)
			} else {
				stubNikkiSettings(t, tc.output, true)
			}
			dir := t.TempDir()
			path := filepath.Join(dir, "config.yaml")
			cache := filepath.Join(dir, "example.mrs")
			key := "rules"
			if tc.mode == "nikki" {
				key = "nikki-rules"
			}
			original := key + ":\n  - RULE-SET,example,DIRECT\n  - MATCH,DIRECT\nrule-providers:\n  example:\n    type: file\n    behavior: domain\n    format: mrs\n    path: ./example.mrs\n"
			files := map[string]string{path: original, path + ".miru.bak": "previous backup", cache: "cached rules"}
			for name, contents := range files {
				if err := os.WriteFile(name, []byte(contents), 0600); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			effectivePath := ""
			if tc.mode == "nikki" {
				effectivePath = filepath.Join(dir, "runtime.yaml")
				runtime := "rules:\n  - RULE-SET,example,DIRECT\n  - MATCH,DIRECT\nrule-providers:\n  example:\n    type: file\n    behavior: domain\n    format: mrs\n"
				if err := os.WriteFile(effectivePath, []byte(runtime), 0600); err != nil {
					t.Fatal(err)
				}
			}
			editor, err := config.NewModeEditor(path, tc.mode)
			if err != nil {
				t.Fatal(err)
			}
			applies := 0
			s := New(Config{Editor: editor, ConfigPath: path, RulesDir: dir, Mode: tc.mode, EffectivePath: effectivePath, Apply: func() error {
				applies++
				return nil
			}})
			mux := http.NewServeMux()
			registerCurrentClientRoutes(s, mux)
			for _, r := range []*http.Request{
				httptest.NewRequest(http.MethodDelete, "/api/rules?name=example&delete_file=true", nil),
				httptest.NewRequest(http.MethodPost, "/api/reload", nil),
			} {
				w := httptest.NewRecorder()
				mux.ServeHTTP(w, r)
				if tc.reject == "" {
					if w.Code != http.StatusOK {
						t.Fatalf("%s: got %d: %s", r.URL.Path, w.Code, w.Body)
					}
				} else if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), tc.reject) || strings.Contains(w.Body.String(), sensitive) {
					t.Fatalf("%s: expected redacted preflight conflict for %q, got %d: %s", r.URL.Path, tc.reject, w.Code, w.Body)
				}
				if tc.reject != "" {
					op := s.traces.lookup(w.Header().Get("X-Miru-Operation"))
					if op == nil || op.snapshot().FirstFailure == nil || op.snapshot().FirstFailure.Code != "uci_conflict" {
						t.Fatalf("missing UCI diagnostic for %s", r.URL.Path)
					}
				}

			}
			if tc.reject == "" {
				if applies != 2 {
					t.Fatalf("expected mutation apply and manual reload, got %d apply calls", applies)
				}
				return
			}
			if applies != 0 {
				t.Fatalf("apply ran %d times despite failing preflight", applies)
			}
			for name, want := range files {
				got, err := os.ReadFile(name)
				if err != nil || string(got) != want {
					t.Fatalf("%s changed despite failed preflight: %q, %v", name, got, err)
				}
			}
			after, err := os.Stat(path)
			if err != nil || !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
				t.Fatal("configuration was rewritten despite failed preflight")
			}
		})
	}
}
