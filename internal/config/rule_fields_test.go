package config

import (
	"slices"
	"testing"
)

func TestRuleFieldsAndStructuredTarget(t *testing.T) {
	parts := []string{" and ", " ((RULE-SET,Shared),(OR,((NETWORK,udp),(DST-PORT,443)))) ", " REJECT ", "src"}
	const logical = " and , ((RULE-SET,Shared),(OR,((NETWORK,udp),(DST-PORT,443)))) , REJECT ,src"
	if got := ruleFields(logical); !slices.Equal(got, parts) {
		t.Fatalf("logical rule fields: %q", got)
	}
	if got := ruleFields("AND,((NETWORK,udp),DIRECT"); got != nil {
		t.Fatalf("unbalanced logical expression was parsed: %q", got)
	}
	e := &YAMLEditor{}
	var err error
	e.node, err = parseMapping([]byte("rules:\n  - MATCH,DIRECT\n"))
	if err != nil {
		t.Fatal(err)
	}
	const route = " rule-set , Shared ,  DIRECT\t ,no-resolve, src "
	for i, rule := range []string{logical, route} {
		if err := e.AddRuleRaw(rule, i); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.AddRule("Shared", "VPN"); err != nil {
		t.Fatal(err)
	}
	if got, want := e.GetRules(), []string{logical, " rule-set , Shared ,  VPN\t ,no-resolve, src ", "MATCH,DIRECT"}; !slices.Equal(got, want) {
		t.Fatalf("rules = %q, want %q", got, want)
	}
}
