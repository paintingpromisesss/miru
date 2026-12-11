package config

import "testing"

func TestRoutingViewDistinguishesAdvancedGroupSettings(t *testing.T) {
	base := "proxy-groups: [{name: pool, type: load-balance, strategy: sticky-sessions, filter: ' foo ', include-all: true}]"
	view, err := ParseRoutingView([]byte(base), "standalone", "test")
	if err != nil {
		t.Fatal(err)
	}
	g := view.Groups[0]
	if !g.IncludeAll || g.Filter != " foo " {
		t.Fatalf("routing view lost authored settings: %+v", g)
	}
	other := g
	other.IncludeAll = false
	if g.RoutingEquivalent(other) {
		t.Fatal("include-all edit was considered equivalent")
	}
}
