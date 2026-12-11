package server

import "strings"

// Mihomo v1.19.x /providers/rules reports YamlRule, TextRule, MrsRule.
// Accept those wire values or the config spellings; never accept an
// unrelated or unknown format as evidence that the requested list loaded.
func matchesControllerRuleFormat(configured, reported string) bool {
	switch strings.ToLower(configured) {
	case "yaml", "text", "mrs":
		return strings.EqualFold(reported, configured) || strings.EqualFold(reported, configured+"Rule")
	}
	return false
}
