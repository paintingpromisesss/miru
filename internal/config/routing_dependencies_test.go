package config

import (
	"fmt"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func routingFixture(t *testing.T, mode, text string) *RoutingView {
	t.Helper()
	var root yaml.Node
	if err := yaml.Unmarshal([]byte(text), &root); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	view, err := BuildRoutingView(&root, mode, "fixture")
	if err != nil {
		t.Fatalf("build view: %v", err)
	}
	return view
}

func findReference(view *RoutingView, kind, name string) bool {
	for _, ref := range view.References {
		if ref.Kind == kind && ref.Name == name {
			return true
		}
	}
	return false
}

func TestRoutingViewCollectsRecognizedReferences(t *testing.T) {
	view := routingFixture(t, "standalone", `
proxies:
  - name: node-a
    type: ss
    dialer-proxy: node-b
  - name: node-b
    type: ss
proxy-groups:
  - name: AUTO
    type: url-test
    proxies: [node-a, DIRECT]
    use: [subscription]
    dialer-proxy: node-b
  - name: CHAIN
    type: relay
    proxies: [AUTO]
proxy-providers:
  subscription:
    type: http
    proxy: node-a
    override:
      dialer-proxy: node-b
rule-providers:
  rules:
    type: file
    behavior: domain
    format: mrs
rules:
  - RULE-SET,rules,AUTO
  - AND,((RULE-SET,rules),(NETWORK,udp)),CHAIN
  - SUB-RULE,(named),AUTO,src=192.0.2.10
  - MATCH,CHAIN
sub-rules:
  named:
    - DOMAIN-SUFFIX,example.org,node-a
    - unsupported
`)
	for _, want := range []struct{ kind, name string }{
		{"group-member", "node-a"},
		{"group-member", "DIRECT"},
		{"group-provider", "subscription"},
		{"group-dialer", "node-b"},
		{"proxy-dialer", "node-b"},
		{"provider-proxy", "node-a"},
		{"provider-dialer", "node-b"},
		{"rule-set", "rules"},
		{"route-target", "AUTO"},
		{"route-target", "CHAIN"},
		{"sub-rule", "named"},
	} {
		if !findReference(view, want.kind, want.name) {
			t.Fatalf("missing %s reference to %q in %+v", want.kind, want.name, view.References)
		}
	}
	if len(view.Opaque) == 0 || !strings.Contains(strings.Join(view.Opaque, ","), "sub-rules.named") {
		t.Fatalf("expected opaque sub-rule location, got %v", view.Opaque)
	}
}

func TestRoutingChangeRejectsNewDependencyProblems(t *testing.T) {
	for _, tc := range []struct {
		name      string
		before    string
		candidate string
		code      string
		contains  string
	}{
		{
			name:   "duplicate identities",
			before: "proxy-groups:\n  - name: ONE\n    type: select\n    proxies: [DIRECT]\n",
			candidate: `
proxy-groups:
  - name: ONE
    type: select
    proxies: [DIRECT]
  - name: one
    type: select
    proxies: [DIRECT]
`,
			code:     "duplicate-identity",
			contains: `duplicate group identity "one"`,
		},
		{
			name:   "duplicate members",
			before: "proxy-groups:\n  - name: ONE\n    type: select\n    proxies: [DIRECT]\n",
			candidate: `
proxy-groups:
  - name: ONE
    type: select
    proxies: [DIRECT, DIRECT]
`,
			code:     "duplicate-member",
			contains: `group "ONE" lists proxy "DIRECT" more than once`,
		},
		{
			name:   "duplicate routes after whitespace and keyword normalization",
			before: "rules:\n  - MATCH,DIRECT\n",
			candidate: `
rules:
  - DOMAIN,example.org,DIRECT
  - " domain , example.org , DIRECT "
  - MATCH,DIRECT
`,
			code:     "duplicate-route",
			contains: "duplicate route",
		},
		{
			name:   "self reference",
			before: "proxy-groups:\n  - name: ONE\n    type: select\n    proxies: [DIRECT]\n",
			candidate: `
proxy-groups:
  - name: ONE
    type: select
    proxies: [ONE]
`,
			code:     "self-reference",
			contains: "self-references",
		},
		{
			name: "cycle through groups",
			before: `
proxy-groups:
  - name: A
    type: select
    proxies: [B]
  - name: B
    type: select
    proxies: [DIRECT]
`,
			candidate: `
proxy-groups:
  - name: A
    type: select
    proxies: [B]
  - name: B
    type: select
    proxies: [A]
`,
			code:     "dependency-cycle",
			contains: "group:A",
		},
		{
			name: "cycle through provider dependency",
			before: `
proxy-groups:
  - name: A
    type: select
    proxies: [DIRECT]
    use: [sub]
proxy-providers:
  sub:
    type: http
    proxy: DIRECT
`,
			candidate: `
proxy-groups:
  - name: A
    type: select
    proxies: [DIRECT]
    use: [sub]
proxy-providers:
  sub:
    type: http
    proxy: A
`,
			code:     "dependency-cycle",
			contains: "proxy-provider:sub",
		},
		{
			name:      "new unresolved target",
			before:    "rules:\n  - MATCH,DIRECT\n",
			candidate: "rules:\n  - DOMAIN,example.org,MISSING\n  - MATCH,DIRECT\n",
			code:      "unresolved-reference",
			contains:  `unknown target "MISSING"`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := routingFixture(t, "standalone", tc.before)
			candidate := routingFixture(t, "standalone", tc.candidate)
			err := ValidateRoutingChange(before, candidate)
			if err == nil {
				t.Fatalf("expected %s rejection", tc.code)
			}
			routingErr, ok := err.(*RoutingError)
			if !ok {
				t.Fatalf("expected RoutingError, got %T: %v", err, err)
			}
			found := false
			for _, issue := range routingErr.Issues {
				if issue.Code == tc.code && strings.Contains(issue.Message, tc.contains) {
					found = true
				}
				if len(issue.Locations) == 0 {
					t.Fatalf("issue %#v has no locations", issue)
				}
			}
			if !found {
				t.Fatalf("missing %s containing %q in %#v", tc.code, tc.contains, routingErr.Issues)
			}
		})
	}
}

func TestRoutingChangeIgnoresUnchangedLegacyDefects(t *testing.T) {
	const legacy = `
proxy-groups:
  - name: LEGACY
    type: select
    proxies: [DIRECT, DIRECT]
rules:
  - DOMAIN,duplicate.example,DIRECT
  - "DOMAIN,duplicate.example,DIRECT"
  - MATCH,DIRECT
`
	before := routingFixture(t, "standalone", legacy)
	candidate := routingFixture(t, "standalone", legacy+"  - DOMAIN,new.example,DIRECT\n")
	if err := ValidateRoutingChange(before, candidate); err != nil {
		t.Fatalf("unrelated edit blocked by pre-existing defects: %v", err)
	}
}

func TestRoutingChangeAcceptsResolvedEdges(t *testing.T) {
	before := routingFixture(t, "standalone", `
proxy-groups:
  - name: AUTO
    type: select
    proxies: [node]
proxies:
  - name: node
    type: direct
`)
	candidate := routingFixture(t, "standalone", `
proxy-groups:
  - name: AUTO
    type: select
    proxies: [node, AUTO2]
  - name: AUTO2
    type: select
    proxies: [node]
proxies:
  - name: node
    type: direct
`)
	if err := ValidateRoutingChange(before, candidate); err != nil {
		t.Fatalf("valid dependency change rejected: %v", err)
	}
}

func TestRoutingCyclesAreBoundedOnDenseGraph(t *testing.T) {
	const nodes = 12
	var b strings.Builder
	b.WriteString("proxy-groups:\n")
	for i := 0; i < nodes; i++ {
		fmt.Fprintf(&b, "  - name: G%d\n    type: select\n    proxies: [", i)
		for j := 0; j < nodes; j++ {
			if j > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "G%d", j)
		}
		b.WriteString("]\n")
	}
	view := routingFixture(t, "standalone", b.String())
	cycles := view.cycles()
	if len(cycles) == 0 {
		t.Fatal("dense graph cycles were not detected")
	}
	if len(cycles) > maxRoutingCycles {
		t.Fatalf("cycles = %d, want at most %d", len(cycles), maxRoutingCycles)
	}
	if introduced := introducedCycles(&RoutingView{}, view); len(introduced) == 0 || len(introduced) > maxRoutingCycles {
		t.Fatalf("introduced cycles = %d, want between 1 and %d", len(introduced), maxRoutingCycles)
	}
}
