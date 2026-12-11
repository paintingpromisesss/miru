package server

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"miru/internal/config"
)

func routingViewFixture(t *testing.T, mode, text string) *config.RoutingView {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	editor, err := config.NewModeEditor(path, mode)
	if err != nil {
		t.Fatal(err)
	}
	view, err := editor.RoutingView()
	if err != nil {
		t.Fatal(err)
	}
	return view
}

const overlayBefore = `
nikki-proxy-groups:
  - name: MANAGED
    type: select
    proxies: [node, inherited-node]
nikki-rules:
  - MATCH,DIRECT
rule-providers:
  managed-rules:
    type: file
    behavior: domain
    format: mrs
`

const overlayRuntime = `
proxies:
  - name: node
    type: direct
  - name: inherited-node
    type: direct
proxy-groups:
  - name: MANAGED
    type: select
    proxies: [node, inherited-node]
  - name: INHERITED
    type: select
    proxies: [inherited-node]
proxy-providers:
  inherited-subscription:
    type: file
    path: ./inherited.yaml
rule-providers:
  managed-rules:
    type: file
    behavior: domain
    format: mrs
  inherited-rules:
    type: file
    behavior: domain
    format: mrs
rules:
  - MATCH,DIRECT
  - DOMAIN-SUFFIX,inherited.example,DIRECT
`

const overlayCandidate = `
nikki-proxy-groups:
  - name: MANAGED
    type: select
    proxies: [INHERITED]
    use: [inherited-subscription]
nikki-rules:
  - RULE-SET,inherited-rules,MANAGED
  - MATCH,DIRECT
rule-providers:
  managed-rules:
    type: file
    behavior: domain
    format: mrs
`

func countGroupsNamed(view *config.RoutingView, name string) int {
	count := 0
	for _, group := range view.Groups {
		if group.Name == name {
			count++
		}
	}
	return count
}

func TestNikkiOverlayReplacesManagedCopyAndKeepsInheritedData(t *testing.T) {
	before := routingViewFixture(t, "nikki", overlayBefore)
	candidate := routingViewFixture(t, "nikki", overlayCandidate)
	runtime := routingViewFixture(t, "standalone", overlayRuntime)

	effective, err := OverlayNikkiRouting(before, candidate, runtime)
	if err != nil {
		t.Fatal(err)
	}
	if got := countGroupsNamed(effective, "MANAGED"); got != 1 {
		t.Fatalf("managed group copied %d times", got)
	}
	if countGroupsNamed(effective, "INHERITED") != 1 {
		t.Fatal("inherited group was dropped")
	}
	foundSuffix := false
	for _, rule := range effective.Rules {
		if rule.Text == "DOMAIN-SUFFIX,inherited.example,DIRECT" {
			foundSuffix = true
			if effective.Rules[len(effective.Rules)-1].Text != rule.Text {
				t.Fatal("runtime suffix is not last")
			}
		}
	}
	if !foundSuffix {
		t.Fatal("runtime rule suffix was dropped")
	}
	for _, ref := range effective.References {
		if ref.Name == "MISSING" {
			t.Fatalf("unexpected reference %#v", ref)
		}
	}
	if err := ValidateNikkiRoutingChange(before, candidate, runtime); err != nil {
		t.Fatalf("inherited-only targets and providers were not resolved: %v", err)
	}
}

func TestNikkiOverlayRejectsUnverifiableRuntime(t *testing.T) {
	before := routingViewFixture(t, "nikki", overlayBefore)
	candidate := routingViewFixture(t, "nikki", overlayCandidate)

	for _, tc := range []struct {
		name    string
		before  *config.RoutingView
		runtime *config.RoutingView
		want    error
	}{
		{
			name:    "missing runtime",
			before:  before,
			runtime: nil,
			want:    ErrNikkiRuntimeUnavailable,
		},
		{
			name:    "empty runtime",
			before:  before,
			runtime: &config.RoutingView{},
			want:    ErrNikkiRuntimeUnavailable,
		},
		{
			name:   "stale rule prefix",
			before: before,
			runtime: routingViewFixture(t, "standalone", `
rules:
  - DOMAIN,other.example,DIRECT
  - MATCH,DIRECT
`),
			want: ErrNikkiRuntimeStale,
		},
		{
			name:   "missing managed copy",
			before: before,
			runtime: routingViewFixture(t, "standalone", `
proxies:
  - name: node
    type: direct
rules:
  - MATCH,DIRECT
`),
			want: ErrNikkiRuntimeStale,
		},
		{
			name:   "ambiguous duplicate managed copy",
			before: before,
			runtime: routingViewFixture(t, "standalone", `
proxies:
  - name: node
    type: direct
  - name: inherited-node
    type: direct
proxy-groups:
  - name: MANAGED
    type: select
    proxies: [node, inherited-node]
  - name: MANAGED
    type: select
    proxies: [node, inherited-node]
rules:
  - MATCH,DIRECT
`),
			want: ErrNikkiRuntimeAmbiguous,
		},
		{
			name:   "ambiguous changed managed definition",
			before: before,
			runtime: routingViewFixture(t, "standalone", `
proxies:
  - name: node
    type: direct
  - name: inherited-node
    type: direct
proxy-groups:
  - name: MANAGED
    type: url-test
    proxies: [node, inherited-node]
rules:
  - MATCH,DIRECT
`),
			want: ErrNikkiRuntimeAmbiguous,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := OverlayNikkiRouting(tc.before, candidate, tc.runtime)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestNikkiOverlayValidationRejectsNewUnresolvedReference(t *testing.T) {
	before := routingViewFixture(t, "nikki", overlayBefore)
	runtime := routingViewFixture(t, "standalone", overlayRuntime)
	candidate := routingViewFixture(t, "nikki", `
nikki-proxy-groups:
  - name: MANAGED
    type: select
    proxies: [node]
nikki-rules:
  - DOMAIN,new.example,MISSING
  - MATCH,DIRECT
`)
	err := ValidateNikkiRoutingChange(before, candidate, runtime)
	if err == nil {
		t.Fatal("expected unresolved inherited dependency rejection")
	}
	routingErr, ok := err.(*config.RoutingError)
	if !ok || len(routingErr.Issues) == 0 || routingErr.Issues[0].Code != "unresolved-reference" {
		t.Fatalf("unexpected error: %#v", err)
	}
}

func TestLoadEffectiveRoutingIsReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.yaml")
	if err := os.WriteFile(path, []byte(overlayRuntime), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	infoBefore, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	view, err := LoadEffectiveRouting(path)
	if err != nil {
		t.Fatal(err)
	}
	if countGroupsNamed(view, "INHERITED") != 1 {
		t.Fatal("effective view omitted inherited group")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	infoAfter, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) || !infoBefore.ModTime().Equal(infoAfter.ModTime()) {
		t.Fatal("reading the effective view rewrote the runtime file")
	}
	if _, err := LoadEffectiveRouting(""); !errors.Is(err, ErrNikkiRuntimeUnavailable) {
		t.Fatalf("missing path error = %v", err)
	}
}
