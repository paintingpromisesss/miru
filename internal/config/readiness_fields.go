package config

// SplitRuleFields preserves nested logical expressions when inspecting a rule.
func SplitRuleFields(row string) []string { return ruleFields(row) }
