package config

import (
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// ErrRulePlacement marks a rejected insertion or positional edit. Callers
// should return 4xx rather than treating it as an internal failure.
var ErrRulePlacement = errors.New("invalid rule placement")

// ruleFields returns the original top-level fields, not a normalized rule.
// Only logical rules use parentheses as delimiters; other payloads can contain them literally.
func ruleFields(rule string) []string {
	kind, rest, ok := strings.Cut(rule, ",")
	if !ok {
		return []string{kind}
	}
	switch strings.ToUpper(strings.TrimSpace(kind)) {
	case "AND", "OR", "NOT":
		if !strings.HasPrefix(strings.TrimSpace(rest), "(") {
			return nil
		}
		depth := 0
		for i, c := range rest {
			switch c {
			case '(':
				depth++
			case ')':
				depth--
				if depth < 0 {
					return nil
				}
			case ',':
				if depth == 0 {
					return append([]string{kind, rest[:i]}, strings.Split(rest[i+1:], ",")...)
				}
			}
		}
		return nil
	default:
		return strings.Split(rule, ",")
	}
}

// IsMatchRule reports a trimmed, case-insensitive MATCH keyword without
// rewriting the scalar.
func IsMatchRule(rule string) bool {
	fields := ruleFields(rule)
	return len(fields) > 0 && strings.EqualFold(strings.TrimSpace(fields[0]), "MATCH")
}

// ResolveInsertIndex turns an optional request position into an index in the
// current rule sequence. -1 (or an omitted position) means before the first
// MATCH, or the end when there is none.
func ResolveInsertIndex(rules []string, index int) (int, error) {
	if index == -1 {
		for i, rule := range rules {
			if IsMatchRule(rule) {
				return i, nil
			}
		}
		return len(rules), nil
	}
	if index < 0 || index > len(rules) {
		return 0, fmt.Errorf("%w: index %d out of range 0-%d", ErrRulePlacement, index, len(rules))
	}
	return index, nil
}

func firstMatchIndex(rules []string) int {
	for i, rule := range rules {
		if IsMatchRule(rule) {
			return i
		}
	}
	return -1
}

func lastOrdinaryIndex(rules []string) int {
	for i := len(rules) - 1; i >= 0; i-- {
		if !IsManagedQuicRule(rules[i]) {
			return i
		}
	}
	return -1
}

func ordinaryRulesAfterMatch(rules []string) int {
	m := firstMatchIndex(rules)
	if m < 0 {
		return 0
	}
	count := 0
	for _, rule := range rules[m+1:] {
		if !IsManagedQuicRule(rule) {
			count++
		}
	}
	return count
}

func isTerminalMatch(rules []string, index int) bool {
	if !IsMatchRule(rules[index]) {
		return false
	}
	for _, rule := range rules[index+1:] {
		if !IsManagedQuicRule(rule) {
			return false
		}
	}
	return true
}

// ValidateRuleInsert guards one insertion. Standalone keeps a single terminal
// fallback; Nikki never accepts a new editable MATCH.
func ValidateRuleInsert(mode string, rules []string, index int, rule string) error {
	if mode == "nikki" {
		if IsMatchRule(rule) {
			return fmt.Errorf("%w: cannot add MATCH to Nikki editable rules", ErrRulePlacement)
		}
		if m := firstMatchIndex(rules); m >= 0 && index > m {
			return fmt.Errorf("%w: cannot insert a route after the legacy MATCH at index %d", ErrRulePlacement, m)
		}
		return nil
	}
	m := firstMatchIndex(rules)
	if IsMatchRule(rule) {
		if m >= 0 {
			return fmt.Errorf("%w: configuration already has a terminal MATCH at index %d", ErrRulePlacement, m)
		}
		if index != len(rules) {
			return fmt.Errorf("%w: a new MATCH must be the last route", ErrRulePlacement)
		}
		return nil
	}
	if m >= 0 && index > m {
		return fmt.Errorf("%w: cannot insert a route after MATCH at index %d", ErrRulePlacement, m)
	}
	return nil
}

// ValidateRuleUpdate guards an in-place edit. A standalone MATCH target may be
// edited; Nikki legacy rows may not be rewritten.
func ValidateRuleUpdate(mode string, rules []string, index int, rule string) error {
	old := rules[index]
	if mode == "nikki" {
		if IsMatchRule(old) {
			return fmt.Errorf("%w: a legacy Nikki MATCH cannot be rewritten", ErrRulePlacement)
		}
		if IsMatchRule(rule) {
			return fmt.Errorf("%w: cannot add MATCH to Nikki editable rules", ErrRulePlacement)
		}
		return nil
	}
	if IsMatchRule(old) {
		if isTerminalMatch(rules, index) && !IsMatchRule(rule) {
			return fmt.Errorf("%w: cannot delete the terminal MATCH", ErrRulePlacement)
		}
		return nil
	}
	if IsMatchRule(rule) {
		if m := firstMatchIndex(rules); m >= 0 {
			return fmt.Errorf("%w: configuration already has a terminal MATCH at index %d", ErrRulePlacement, m)
		}
		if index != lastOrdinaryIndex(rules) {
			return fmt.Errorf("%w: a new MATCH must be the last route", ErrRulePlacement)
		}
	}
	return nil
}

// ValidateRuleDelete prevents removing a standalone terminal fallback. A
// legacy Nikki MATCH may be removed.
func ValidateRuleDelete(mode string, rules []string, index int) error {
	if mode != "nikki" && isTerminalMatch(rules, index) {
		return fmt.Errorf("%w: cannot delete the terminal MATCH", ErrRulePlacement)
	}
	return nil
}

func moveRules(rules []string, from, to int) []string {
	without := make([]string, 0, len(rules)-1)
	without = append(without, rules[:from]...)
	without = append(without, rules[from+1:]...)
	result := make([]string, 0, len(rules))
	result = append(result, without[:to]...)
	result = append(result, rules[from])
	result = append(result, without[to:]...)
	return result
}

// ValidateRuleMove rejects moving a standalone MATCH earlier, placing routes
// after it, or moving a legacy Nikki MATCH at all.
func ValidateRuleMove(mode string, rules []string, from, to int) error {
	if from == to {
		return nil
	}
	if mode == "nikki" && IsMatchRule(rules[from]) {
		return fmt.Errorf("%w: a legacy Nikki MATCH cannot be moved", ErrRulePlacement)
	}
	if firstMatchIndex(rules) >= 0 && ordinaryRulesAfterMatch(moveRules(rules, from, to)) > ordinaryRulesAfterMatch(rules) {
		if mode == "nikki" {
			return fmt.Errorf("%w: cannot move a route behind the legacy MATCH", ErrRulePlacement)
		}
		return fmt.Errorf("%w: cannot move MATCH earlier or place a route after it", ErrRulePlacement)
	}
	return nil
}

func sequenceRules(nodes []*yaml.Node) ([]string, bool) {
	rules := make([]string, 0, len(nodes))
	for _, n := range nodes {
		if n.Kind != yaml.ScalarNode || n.ShortTag() != "!!str" {
			return nil, false
		}
		rules = append(rules, n.Value)
	}
	return rules, true
}

func (e *YAMLEditor) AddRule(ruleSet, proxyGroup string) error {
	return e.AddRuleAt(ruleSet, proxyGroup, -1)
}

// AddRuleAt inserts or retargets a unique route. index refers to the original
// sequence: insert before that row; -1 keeps an existing position.
func (e *YAMLEditor) AddRuleAt(ruleSet, proxyGroup string, index int) error {
	return e.EditRuleSetRoute(ruleSet, proxyGroup, nil, index, nil)
}

// ErrRuleSelection means a provider name alone is ambiguous or a selected
// row does not belong to it. Never guess which of several routes to edit.
var ErrRuleSelection = errors.New("select the exact RULE-SET route")

// EditRuleSetRoute uses sourceIndex to identify the original scalar, and
// index to place it. A nil sourceIndex is sufficient only for a unique or
// new route. A nil noResolve leaves all existing options untouched.
func (e *YAMLEditor) EditRuleSetRoute(ruleSet, proxyGroup string, sourceIndex *int, index int, noResolve *bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if index < -1 {
		return fmt.Errorf("%w: index %d out of range", ErrRulePlacement, index)
	}

	section := e.readSection("rules")
	if section == nil {
		section = e.ensureSection("rules", yaml.SequenceNode, "!!seq")
	}
	if section.Kind != yaml.SequenceNode {
		return fmt.Errorf("%w: rules section is not a sequence", ErrRulePlacement)
	}

	if strings.ContainsAny(ruleSet+proxyGroup, ",\r\n") {
		return fmt.Errorf("%w: invalid ruleset or target name", ErrRulePlacement)
	}
	rules, oneToOne := sequenceRules(section.Content)
	if sourceIndex != nil && (!oneToOne || *sourceIndex < 0 || *sourceIndex >= len(section.Content)) {
		return fmt.Errorf("%w: invalid source index", ErrRulePlacement)
	}

	existing := -1
	for i, n := range section.Content {
		if sourceIndex != nil && i != *sourceIndex || n.Kind != yaml.ScalarNode || n.ShortTag() != "!!str" {
			continue
		}
		parts := ruleFields(n.Value)
		if len(parts) >= 3 && strings.EqualFold(strings.TrimSpace(parts[0]), "RULE-SET") && strings.TrimSpace(parts[1]) == ruleSet {
			if existing >= 0 {
				return fmt.Errorf("%w: multiple routes use this ruleset; provide route_index", ErrRuleSelection)
			}
			existing = i
		}
	}
	if sourceIndex != nil && existing < 0 {
		return fmt.Errorf("%w: source row is not a route for the named ruleset", ErrRuleSelection)
	}
	if existing < 0 && proxyGroup == "" {
		return fmt.Errorf("%w: a target is required to create a route", ErrRulePlacement)
	}
	newRuleStr := fmt.Sprintf("RULE-SET,%s,%s", ruleSet, proxyGroup)
	if noResolve != nil && *noResolve {
		newRuleStr += ",no-resolve"
	}

	if existing >= 0 {
		adjusted := -1
		if index != -1 {
			if !oneToOne {
				return fmt.Errorf("%w: rules sequence contains non-string entries; positional edits are not supported", ErrRulePlacement)
			}
			if index < 0 || index > len(rules) {
				return fmt.Errorf("%w: index %d out of range 0-%d", ErrRulePlacement, index, len(rules))
			}
			if index != existing && index != existing+1 {
				adjusted = index
				if index > existing {
					adjusted--
				}
				without := append([]string{}, rules[:existing]...)
				without = append(without, rules[existing+1:]...)
				if err := ValidateRuleInsert(e.mode, without, adjusted, newRuleStr); err != nil {
					return err
				}
			}
		}

		node := section.Content[existing]
		parts := ruleFields(node.Value)
		if proxyGroup != "" {
			target := strings.TrimSpace(parts[2])
			if target == "" {
				parts[2] += proxyGroup
			} else {
				parts[2] = strings.Replace(parts[2], target, proxyGroup, 1)
			}
		}
		if noResolve != nil {
			found := false
			kept := parts[:3]
			for _, opt := range parts[3:] {
				if strings.EqualFold(strings.TrimSpace(opt), "no-resolve") {
					found = true
					if !*noResolve {
						continue
					}
				}
				kept = append(kept, opt)
			}
			parts = kept
			if *noResolve && !found {
				parts = append(parts, "no-resolve")
			}
		}
		node.Value = strings.Join(parts, ",")

		if adjusted < 0 {
			return nil
		}
		withoutNodes := append([]*yaml.Node{}, section.Content[:existing]...)
		withoutNodes = append(withoutNodes, section.Content[existing+1:]...)
		result := append([]*yaml.Node{}, withoutNodes[:adjusted]...)
		result = append(result, node)
		result = append(result, withoutNodes[adjusted:]...)
		section.Content = result
		return nil
	}

	if !oneToOne && index != -1 {
		return fmt.Errorf("%w: rules sequence contains non-string entries; positional edits are not supported", ErrRulePlacement)
	}
	if oneToOne {
		resolved, err := ResolveInsertIndex(rules, index)
		if err != nil {
			return err
		}
		if err := ValidateRuleInsert(e.mode, rules, resolved, newRuleStr); err != nil {
			return err
		}
		index = resolved
	} else {
		// Default insertion stays before the first MATCH even when an unrelated
		// non-string entry prevents one-for-one positional mapping.
		index = len(section.Content)
		scalarRules := make([]string, 0, len(section.Content))
		for i, n := range section.Content {
			if n.Kind != yaml.ScalarNode {
				continue
			}
			scalarRules = append(scalarRules, n.Value)
			if IsMatchRule(n.Value) {
				if index == len(section.Content) {
					index = i
				}
			}
		}
		resolved, err := ResolveInsertIndex(scalarRules, -1)
		if err != nil {
			return err
		}
		if err := ValidateRuleInsert(e.mode, scalarRules, resolved, newRuleStr); err != nil {
			return err
		}
	}

	ruleNode := &yaml.Node{
		Kind:  yaml.ScalarNode,
		Tag:   "!!str",
		Value: newRuleStr,
	}
	before := append([]*yaml.Node{}, section.Content[:index]...)
	after := append([]*yaml.Node{}, section.Content[index:]...)
	section.Content = append(before, append([]*yaml.Node{ruleNode}, after...)...)

	return nil
}

func (e *YAMLEditor) RemoveRule(ruleSet string) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	section := e.readSection("rules")
	if section == nil || section.Kind != yaml.SequenceNode {
		return fmt.Errorf("rules section not found")
	}

	var filtered []*yaml.Node
	removed := false

	for _, n := range section.Content {
		if n.Kind == yaml.ScalarNode {
			parts := strings.Split(n.Value, ",")
			if len(parts) >= 2 &&
				strings.EqualFold(strings.TrimSpace(parts[0]), "RULE-SET") &&
				strings.TrimSpace(parts[1]) == ruleSet {
				removed = true
				continue
			}
		}
		filtered = append(filtered, n)
	}

	if !removed {
		return fmt.Errorf("rule for rule-set %q not found", ruleSet)
	}

	var finalFiltered []*yaml.Node
	for _, n := range filtered {
		if n.Kind == yaml.ScalarNode && isQuicRuleForRuleSet(n.Value, ruleSet) {
			continue
		}
		finalFiltered = append(finalFiltered, n)
	}

	section.Content = finalFiltered
	return nil
}

func (e *YAMLEditor) GetRules() []string {
	e.mu.RLock()
	defer e.mu.RUnlock()

	section := e.readSection("rules")
	if section == nil || section.Kind != yaml.SequenceNode {
		return nil
	}
	var rules []string
	for _, n := range section.Content {
		if n.Kind == yaml.ScalarNode {
			rules = append(rules, n.Value)
		}
	}
	return rules
}

func (e *YAMLEditor) GetRuleSetNames() []string {
	e.mu.RLock()
	defer e.mu.RUnlock()

	section := e.readSection("rules")
	if section == nil || section.Kind != yaml.SequenceNode {
		return nil
	}
	var names []string
	seen := make(map[string]bool)

	for _, n := range section.Content {
		if n.Kind == yaml.ScalarNode {
			parts := strings.Split(n.Value, ",")
			if len(parts) >= 2 && strings.EqualFold(strings.TrimSpace(parts[0]), "RULE-SET") {
				name := strings.TrimSpace(parts[1])
				if name != "" && !seen[name] {
					seen[name] = true
					names = append(names, name)
				}
			}
		}
	}
	return names
}

func (e *YAMLEditor) AddRuleRaw(ruleStr string, index int) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if strings.TrimSpace(ruleStr) == "" {
		return fmt.Errorf("rule string cannot be empty")
	}
	if index < -1 {
		return fmt.Errorf("%w: index %d out of range", ErrRulePlacement, index)
	}

	section := e.readSection("rules")
	if section == nil {
		section = e.ensureSection("rules", yaml.SequenceNode, "!!seq")
	}
	if section.Kind != yaml.SequenceNode {
		return fmt.Errorf("%w: rules section is not a sequence", ErrRulePlacement)
	}

	rules, oneToOne := sequenceRules(section.Content)
	insertIdx := -1
	if oneToOne {
		resolved, err := ResolveInsertIndex(rules, index)
		if err != nil {
			return err
		}
		if err := ValidateRuleInsert(e.mode, rules, resolved, ruleStr); err != nil {
			return err
		}
		insertIdx = resolved
	} else {
		if index != -1 {
			return fmt.Errorf("%w: rules sequence contains non-string entries; positional edits are not supported", ErrRulePlacement)
		}
		insertIdx = len(section.Content)
		scalarRules := make([]string, 0, len(section.Content))
		for i, n := range section.Content {
			if n.Kind != yaml.ScalarNode {
				continue
			}
			scalarRules = append(scalarRules, n.Value)
			if insertIdx == len(section.Content) && IsMatchRule(n.Value) {
				insertIdx = i
			}
		}
		resolved, err := ResolveInsertIndex(scalarRules, -1)
		if err != nil {
			return err
		}
		if err := ValidateRuleInsert(e.mode, scalarRules, resolved, ruleStr); err != nil {
			return err
		}
	}

	ruleNode := &yaml.Node{
		Kind:  yaml.ScalarNode,
		Tag:   "!!str",
		Value: ruleStr,
	}
	before := append([]*yaml.Node{}, section.Content[:insertIdx]...)
	after := append([]*yaml.Node{}, section.Content[insertIdx:]...)
	section.Content = append(before, append([]*yaml.Node{ruleNode}, after...)...)

	return nil
}

func (e *YAMLEditor) UpdateRuleAt(index int, ruleStr string) (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if strings.TrimSpace(ruleStr) == "" {
		return false, fmt.Errorf("rule string cannot be empty")
	}

	section := e.readSection("rules")
	if section == nil || section.Kind != yaml.SequenceNode {
		return false, fmt.Errorf("rules section not found")
	}

	if index < 0 || index >= len(section.Content) {
		return false, fmt.Errorf("rule index %d out of bounds (0-%d)", index, len(section.Content)-1)
	}

	rules, oneToOne := sequenceRules(section.Content)
	if !oneToOne {
		return false, fmt.Errorf("%w: rules sequence contains non-string entries; positional edits are not supported", ErrRulePlacement)
	}

	node := section.Content[index]
	if node.Value == ruleStr {
		return false, nil
	}
	if err := ValidateRuleUpdate(e.mode, rules, index, ruleStr); err != nil {
		return false, err
	}
	node.Value = ruleStr
	return true, nil
}

func (e *YAMLEditor) DeleteRuleAt(index int) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	section := e.readSection("rules")
	if section == nil || section.Kind != yaml.SequenceNode {
		return fmt.Errorf("rules section not found")
	}

	if index < 0 || index >= len(section.Content) {
		return fmt.Errorf("rule index %d out of bounds (0-%d)", index, len(section.Content)-1)
	}

	rules, oneToOne := sequenceRules(section.Content)
	if !oneToOne {
		return fmt.Errorf("%w: rules sequence contains non-string entries; positional edits are not supported", ErrRulePlacement)
	}
	if err := ValidateRuleDelete(e.mode, rules, index); err != nil {
		return err
	}

	section.Content = append(section.Content[:index], section.Content[index+1:]...)
	return nil
}

func (e *YAMLEditor) MoveRule(fromIndex, toIndex int) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	section := e.readSection("rules")
	if section == nil || section.Kind != yaml.SequenceNode {
		return fmt.Errorf("rules section not found")
	}

	n := len(section.Content)
	if fromIndex < 0 || fromIndex >= n {
		return fmt.Errorf("fromIndex %d out of bounds (0-%d)", fromIndex, n-1)
	}
	if toIndex < 0 || toIndex >= n {
		return fmt.Errorf("toIndex %d out of bounds (0-%d)", toIndex, n-1)
	}
	if fromIndex == toIndex {
		return nil
	}

	rules, oneToOne := sequenceRules(section.Content)
	if !oneToOne {
		return fmt.Errorf("%w: rules sequence contains non-string entries; positional edits are not supported", ErrRulePlacement)
	}
	if err := ValidateRuleMove(e.mode, rules, fromIndex, toIndex); err != nil {
		return err
	}

	elem := section.Content[fromIndex]
	// Remove fromIndex
	without := append(section.Content[:fromIndex], section.Content[fromIndex+1:]...)
	// Insert at toIndex
	result := make([]*yaml.Node, 0, n)
	result = append(result, without[:toIndex]...)
	result = append(result, elem)
	result = append(result, without[toIndex:]...)

	section.Content = result
	return nil
}

// RulesForPositions preserves the physical YAML position of every row. An
// invalid row is represented by an empty placeholder; position-based writes
// must reject the sequence until it is repaired outside the editor.
func (e *YAMLEditor) RulesForPositions() ([]string, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	section := e.readSection("rules")
	if section == nil {
		return []string{}, true
	}
	if section.Kind != yaml.SequenceNode {
		return []string{}, false
	}
	rules := make([]string, len(section.Content))
	valid := true
	for i, n := range section.Content {
		if n.Kind != yaml.ScalarNode || n.ShortTag() != "!!str" || strings.TrimSpace(n.Value) == "" {
			valid = false
			continue
		}
		rules[i] = n.Value
	}
	return rules, valid
}
