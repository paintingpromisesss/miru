package config

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

const maxInlineRules = 20000

var ErrRuleProviderExists = errors.New("rule provider already exists")
var ErrInlineProviderNotFound = errors.New("inline rule provider not found")

func ValidateInlinePayload(payload []string) error {
	if len(payload) == 0 || len(payload) > maxInlineRules {
		return fmt.Errorf("payload must contain 1 to %d rules", maxInlineRules)
	}
	for i, row := range payload {
		if !validInlineRule(row, 0) {
			return fmt.Errorf("invalid inline rule at line %d: use a supported condition without a route destination", i+1)
		}
	}
	return nil
}

func validInlineRule(row string, depth int) bool {
	if depth > 16 || len(row) > 4096 || strings.ContainsAny(row, "\x00\r\n") {
		return false
	}
	kind, rest, found := strings.Cut(row, ",")
	kind, rest = strings.ToUpper(strings.TrimSpace(kind)), strings.TrimSpace(rest)
	if !found || rest == "" {
		return false
	}
	if kind == "AND" || kind == "OR" || kind == "NOT" {
		children, ok := inlineChildren(rest)
		if !ok || (kind == "NOT" && len(children) != 1) || (kind != "NOT" && len(children) < 2) {
			return false
		}
		for _, child := range children {
			if !validInlineRule(child, depth+1) {
				return false
			}
		}
		return true
	}
	payload, flags, _ := strings.Cut(rest, ",")
	payload = strings.TrimSpace(payload)
	if payload == "" {
		return false
	}
	opts := false
	switch kind {
	case "IP-CIDR", "IP-CIDR6", "IP-SUFFIX", "GEOIP", "IP-ASN":
		opts = true
	}
	if flags != "" {
		if !opts {
			return false
		}
		seen := map[string]bool{}
		for _, flag := range strings.Split(flags, ",") {
			flag = strings.TrimSpace(flag)
			if (flag != "no-resolve" && flag != "src") || seen[flag] {
				return false
			}
			seen[flag] = true
		}
	} else if strings.Contains(rest, ",") {
		return false
	}
	switch kind {
	case "DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD", "DOMAIN-WILDCARD":
		return !strings.ContainsAny(payload, "/:\\()") && strings.IndexFunc(payload, unicode.IsSpace) < 0
	case "DOMAIN-REGEX", "PROCESS-NAME-REGEX", "PROCESS-PATH-REGEX":
		_, err := regexp.Compile(payload)
		return err == nil
	case "IP-CIDR", "IP-CIDR6", "SRC-IP-CIDR", "IP-SUFFIX", "SRC-IP-SUFFIX":
		prefix, err := netip.ParsePrefix(payload)
		return err == nil && (kind != "IP-CIDR6" || prefix.Addr().Is6())
	case "DST-PORT", "SRC-PORT", "IN-PORT":
		return inlineNumberList(payload, 1, 65535)
	case "UID":
		return inlineNumberList(payload, 0, 1<<32-1)
	case "DSCP":
		return inlineNumberList(payload, 0, 63)
	case "IP-ASN", "SRC-IP-ASN":
		_, err := strconv.ParseUint(payload, 10, 32)
		return err == nil
	case "NETWORK":
		return strings.EqualFold(payload, "tcp") || strings.EqualFold(payload, "udp")
	case "GEOSITE", "GEOIP", "SRC-GEOIP", "IN-TYPE":
		return strings.IndexFunc(payload, unicode.IsSpace) < 0 && !strings.ContainsAny(payload, "\\/()")
	case "PROCESS-NAME", "PROCESS-PATH", "PROCESS-NAME-WILDCARD", "PROCESS-PATH-WILDCARD", "IN-USER", "IN-NAME", "REMATCH-NAME":
		return true
	default:
		return false
	}
}

func inlineNumberList(payload string, min, max uint64) bool {
	if strings.HasPrefix(payload, "[") && strings.HasSuffix(payload, "]") {
		payload = payload[1 : len(payload)-1]
	}
	for _, part := range strings.Split(payload, "/") {
		start, end, rangeFound := strings.Cut(strings.TrimSpace(part), "-")
		n, err := strconv.ParseUint(strings.TrimSpace(start), 10, 64)
		if err != nil || n < min || n > max {
			return false
		}
		if rangeFound {
			m, e := strconv.ParseUint(strings.TrimSpace(end), 10, 64)
			if e != nil || m < n || m > max {
				return false
			}
		}
	}
	return true
}

func inlineChildren(value string) ([]string, bool) {
	if !strings.HasPrefix(value, "(") || !strings.HasSuffix(value, ")") {
		return nil, false
	}
	rest := strings.TrimSpace(value[1 : len(value)-1])
	var children []string
	for rest != "" {
		if rest[0] != '(' {
			return nil, false
		}
		end, n := 0, 0
		for i, c := range rest {
			if c == '(' {
				n++
			}
			if c == ')' {
				n--
				if n == 0 {
					end = i
					break
				}
			}
		}
		if end == 0 {
			return nil, false
		}
		children = append(children, rest[1:end])
		rest = strings.TrimSpace(rest[end+1:])
		if rest == "" {
			return children, true
		}
		if !strings.HasPrefix(rest, ",") {
			return nil, false
		}
		rest = strings.TrimSpace(rest[1:])
	}
	return nil, false
}

func (e *YAMLEditor) StoreInlineRuleset(name string, payload []string, create bool) error {
	if strings.TrimSpace(name) != name || strings.ContainsAny(name, ",()") {
		return fmt.Errorf("invalid ruleset name")
	}
	if err := ValidateProviderName(name); err != nil {
		return err
	}
	if err := ValidateInlinePayload(payload); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	section := e.ensureSection("rule-providers", yaml.MappingNode, "!!map")
	if section.Kind != yaml.MappingNode {
		return fmt.Errorf("rule-providers is not a mapping")
	}
	node, _ := mappingValue(section, name)
	if create && node != nil {
		return ErrRuleProviderExists
	}
	if !create && (node == nil || ruleProviderEntryFromNode(&yaml.Node{Value: name}, node).Type != "inline") {
		return ErrInlineProviderNotFound
	}
	if node == nil {
		node = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		setMappingNode(section, name, node)
	}
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("inline ruleset is not a mapping")
	}
	setMappingScalar(node, "type", "!!str", "inline")
	setMappingScalar(node, "behavior", "!!str", "classical")
	for _, key := range []string{"url", "path", "interval", "format"} {
		deleteMappingKey(node, key)
	}
	rows := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, row := range payload {
		rows.Content = append(rows.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: row})
	}
	setMappingNode(node, "payload", rows)
	return nil
}
