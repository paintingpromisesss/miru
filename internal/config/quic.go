package config

import (
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

type managedQuic struct {
	global  bool
	ruleSet string
	ok      bool
}

// parseManagedQuic recognizes only the generated shapes. Provider names are exact.
func parseManagedQuic(rule string) managedQuic {
	fields := ruleFields(rule)
	if len(fields) != 3 ||
		!strings.EqualFold(strings.TrimSpace(fields[0]), "AND") ||
		!strings.EqualFold(strings.TrimSpace(fields[2]), "REJECT") {
		return managedQuic{}
	}
	inner := strings.TrimSpace(fields[1])
	if len(inner) < 2 || inner[0] != '(' || inner[len(inner)-1] != ')' {
		return managedQuic{}
	}
	items := splitQuicItems(inner[1 : len(inner)-1])
	if len(items) == 2 {
		a, b := quicItem(items[0]), quicItem(items[1])
		if len(a) == 2 && len(b) == 2 &&
			strings.EqualFold(a[0], "NETWORK") && strings.EqualFold(a[1], "udp") &&
			strings.EqualFold(b[0], "DST-PORT") && strings.TrimSpace(b[1]) == "443" {
			return managedQuic{global: true, ok: true}
		}
	}
	if len(items) == 3 {
		a, b, c := quicItem(items[0]), quicItem(items[1]), quicItem(items[2])
		if len(a) == 2 && len(b) == 2 && len(c) == 2 &&
			strings.EqualFold(a[0], "RULE-SET") &&
			strings.EqualFold(b[0], "NETWORK") && strings.EqualFold(b[1], "udp") &&
			strings.EqualFold(c[0], "DST-PORT") && strings.TrimSpace(c[1]) == "443" {
			name := strings.TrimSpace(a[1])
			if name != "" {
				return managedQuic{ruleSet: name, ok: true}
			}
		}
	}
	return managedQuic{}
}

func splitQuicItems(s string) []string {
	var items []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				items = append(items, s[start:i])
				start = i + 1
			}
		}
	}
	return append(items, s[start:])
}

func quicItem(s string) []string {
	s = strings.TrimSpace(s)
	if len(s) < 2 || s[0] != '(' || s[len(s)-1] != ')' {
		return nil
	}
	parts := strings.Split(s[1:len(s)-1], ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func isQuicRuleForRuleSet(ruleStr, ruleSet string) bool {
	q := parseManagedQuic(ruleStr)
	return q.ok && !q.global && q.ruleSet == ruleSet
}

func isGlobalQuicRule(ruleStr string) bool {
	q := parseManagedQuic(ruleStr)
	return q.ok && q.global
}

func IsManagedQuicRule(rule string) bool {
	return parseManagedQuic(rule).ok
}

func quicRuleSet(rule string) (string, bool) {
	fields := ruleFields(rule)
	if len(fields) >= 2 && strings.EqualFold(strings.TrimSpace(fields[0]), "RULE-SET") {
		name := strings.TrimSpace(fields[1])
		return name, name != ""
	}
	return "", false
}

func (e *YAMLEditor) HasRuleSetRoute(ruleSet string) bool {
	e.mu.RLock()
	defer e.mu.RUnlock()

	section := e.readSection("rules")
	if section == nil || section.Kind != yaml.SequenceNode {
		return false
	}
	for _, n := range section.Content {
		if n.Kind != yaml.ScalarNode {
			continue
		}
		if name, ok := quicRuleSet(n.Value); ok && name == ruleSet {
			return true
		}
	}
	return false
}

func (e *YAMLEditor) HasQuicRule(ruleSet string) bool {
	return e.automaticQuicSettings()[ruleSet]
}

func (e *YAMLEditor) HasGlobalQuicRule() bool {
	return e.automaticGlobal()
}

func (e *YAMLEditor) automaticGlobal() bool {
	_, global := e.AutomaticQuicSettings()
	return global
}

func (e *YAMLEditor) automaticQuicSettings() map[string]bool {
	settings, _ := e.AutomaticQuicSettings()
	return settings
}

// AutomaticQuicSettings reports the generated QUIC blocks currently present.
func (e *YAMLEditor) AutomaticQuicSettings() (map[string]bool, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	settings := make(map[string]bool)
	global := false
	section := e.readSection("rules")
	if section == nil || section.Kind != yaml.SequenceNode {
		return settings, global
	}
	for _, n := range section.Content {
		if n.Kind != yaml.ScalarNode {
			continue
		}
		q := parseManagedQuic(n.Value)
		if !q.ok {
			continue
		}
		if q.global {
			global = true
		} else {
			settings[q.ruleSet] = true
		}
	}
	return settings, global
}

// ReconcileQuic keeps one generated block per enabled rule set before its first
// route, removes duplicates and orphaned blocks, and keeps global first.
func (e *YAMLEditor) ReconcileQuic(settings map[string]bool, global bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	section := e.readSection("rules")
	if section != nil && section.Kind != yaml.SequenceNode {
		return fmt.Errorf("rules section must be a sequence")
	}
	if section == nil {
		if !global && len(settings) == 0 {
			return nil
		}
		section = e.ensureSection("rules", yaml.SequenceNode, "!!seq")
	}

	existing := make(map[string]*yaml.Node)
	var existingGlobal *yaml.Node
	ordinary := make([]*yaml.Node, 0, len(section.Content))
	for _, n := range section.Content {
		if n.Kind != yaml.ScalarNode {
			ordinary = append(ordinary, n)
			continue
		}
		q := parseManagedQuic(n.Value)
		if !q.ok {
			ordinary = append(ordinary, n)
			continue
		}
		if q.global {
			if existingGlobal == nil {
				existingGlobal = n
			}
			continue
		}
		if existing[q.ruleSet] == nil {
			existing[q.ruleSet] = n
		}
	}

	first := make(map[string]int)
	for i, n := range ordinary {
		if n.Kind != yaml.ScalarNode {
			continue
		}
		if name, ok := quicRuleSet(n.Value); ok {
			if _, seen := first[name]; !seen {
				first[name] = i
			}
		}
	}

	insertBefore := make(map[int][]*yaml.Node)
	names := make([]string, 0, len(settings))
	for name, enabled := range settings {
		if enabled {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		idx, ok := first[name]
		if !ok {
			continue
		}
		node := existing[name]
		if node == nil {
			node = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: quicRuleSetValue(name)}
		}
		insertBefore[idx] = append(insertBefore[idx], node)
	}

	result := make([]*yaml.Node, 0, len(ordinary)+len(names)+1)
	if global {
		node := existingGlobal
		if node == nil {
			node = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "AND,((NETWORK,udp),(DST-PORT,443)),REJECT"}
		}
		result = append(result, node)
	}
	for i, n := range ordinary {
		result = append(result, insertBefore[i]...)
		result = append(result, n)
	}
	section.Content = result
	return nil
}

func quicRuleSetValue(ruleSet string) string {
	return fmt.Sprintf("AND,((RULE-SET,%s),(NETWORK,udp),(DST-PORT,443)),REJECT", ruleSet)
}

func (e *YAMLEditor) SetQuicRule(ruleSet string, enable bool) error {
	settings, global := e.AutomaticQuicSettings()
	if enable && !e.HasRuleSetRoute(ruleSet) {
		return fmt.Errorf("rule-set %q has no route; add a route before enabling QUIC", ruleSet)
	}
	if enable {
		settings[ruleSet] = true
	} else {
		delete(settings, ruleSet)
	}
	return e.ReconcileQuic(settings, global)
}

func (e *YAMLEditor) SetGlobalQuicRule(enable bool) error {
	settings, _ := e.AutomaticQuicSettings()
	return e.ReconcileQuic(settings, enable)
}
