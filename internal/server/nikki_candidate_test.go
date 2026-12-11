package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNikkiSelectionStaysOnTheConfiguredCachedProfile(t *testing.T) {
	base := nikkiProfileInputs{Profile: "subscription:primary", CoreOnly: "0", FileMixin: "1", GenerateRules: "0", NetworkProxy: "0"}
	home := t.TempDir()
	path, err := base.selectedPath(home)
	if err != nil || path != filepath.Join(home, "subscriptions", "primary.yaml") {
		t.Fatalf("path %q err %v", path, err)
	}
	base.Profile = "file:home.yaml"
	path, err = base.selectedPath(home)
	if err != nil || path != filepath.Join(home, "profiles", "home.yaml") {
		t.Fatalf("path %q err %v", path, err)
	}
	base.FileMixin = "0"
	if _, err = base.selectedPath(home); err == nil {
		t.Fatal("disabled mixin accepted")
	}
}

func TestNikkiRuntimeCandidateMatchesUpstreamYQ(t *testing.T) {
	yq, core := os.Getenv("MIRU_TEST_YQ"), os.Getenv("MIRU_TEST_MIHOMO")
	if yq == "" || core == "" {
		t.Skip("set MIRU_TEST_YQ and MIRU_TEST_MIHOMO for parity test")
	}
	dir := t.TempDir()
	base := []byte(`mode: rule
geo-auto-update: false
authentication: ["old:fixture"]
rules: ["DOMAIN,inherited.example,DIRECT", "MATCH,DIRECT"]
`)
	before := []byte(`nikki-rules: ["RULE-SET,custom,DIRECT", "DOMAIN,before.example,DIRECT"]
rule-providers:
  custom:
    type: inline
    behavior: classical
    payload: ["DOMAIN,old.example"]
`)
	after := []byte(`nikki-rules: ["DOMAIN,new.example,DIRECT"]
`)
	uci := []byte(`{"authentication":["local:fixture"],"log-level":"warning"}`)
	input := nikkiProfileInputs{Overwrite: map[string]string{"authentication": "1"}, NetworkProxy: "0"}
	for name, data := range map[string][]byte{"base.yaml": base, "before.yaml": before, "uci.yaml": uci} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	basePath := filepath.Join(dir, "base.yaml")
	if _, err := nikkiCommand(t.Context(), yq, "-M", "-i", "del(.authentication)", basePath); err != nil {
		t.Fatal(err)
	}
	// Reference ordering from Nikki's v1 service start path.
	ref := `... comments="" | . as $item ireduce ({}; . * $item ) | .proxies = .nikki-proxies + .proxies | del(.nikki-proxies) | .proxy-groups = .nikki-proxy-groups + .proxy-groups | del(.nikki-proxy-groups) | .rules = .nikki-rules + .rules | del(.nikki-rules) | explode(.)`
	active, err := nikkiCommand(t.Context(), yq, "-M", "eval-all", ref, basePath, filepath.Join(dir, "before.yaml"), filepath.Join(dir, "uci.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	result, err := buildNikkiCandidate(t.Context(), input, base, before, after, uci, active, dir, yq, core)
	if err != nil {
		t.Fatal(err)
	}
	next := string(result.next)
	if !strings.Contains(next, "DOMAIN,new.example,DIRECT") || strings.Contains(next, "before.example") || strings.Contains(next, "custom:") || strings.Contains(next, "old:fixture") {
		t.Fatalf("candidate did not drop obsolete entries: %q", next)
	}
	if strings.Index(next, "new.example") >= strings.Index(next, "inherited.example") {
		t.Fatal("Nikki route prefix order was lost")
	}
	if _, err = buildNikkiCandidate(t.Context(), input, base, before, after, uci, append([]byte("port: 9999\n"), active...), dir, yq, core); err == nil || !strings.Contains(err.Error(), "reproduce") {
		t.Fatalf("running drift accepted: %v", err)
	}
	failed := []byte("nikki-rules: [\"UNKNOWN-BAD-RULE,ignored,DIRECT\"]\n")
	if _, err = buildNikkiCandidate(t.Context(), input, base, before, failed, uci, active, dir, yq, core); err == nil || !strings.Contains(err.Error(), "rejected") {
		t.Fatalf("invalid candidate accepted: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 3 {
		t.Fatalf("temporary candidate not removed: entries=%v err=%v", entries, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = buildNikkiCandidate(ctx, input, base, before, after, uci, active, dir, yq, core); err == nil {
		t.Fatal("canceled candidate accepted")
	}
}
