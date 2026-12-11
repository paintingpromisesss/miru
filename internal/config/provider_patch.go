package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// StringPatch distinguishes an absent field, an explicit null, and a value.
type StringPatch struct {
	Present bool
	Null    bool
	Value   string
}

type IntPatch struct {
	Present bool
	Null    bool
	Value   int
}

type BoolPatch struct {
	Present bool
	Null    bool
	Value   bool
}

type HealthCheckPatch struct {
	Present        bool
	Null           bool
	Enable         BoolPatch
	URL            StringPatch
	Interval       IntPatch
	Timeout        IntPatch
	Lazy           BoolPatch
	ExpectedStatus StringPatch
}

type ProxyProviderPatch struct {
	Name          StringPatch
	Type          StringPatch
	URL           StringPatch
	Path          StringPatch
	Interval      IntPatch
	Filter        StringPatch
	ExcludeFilter StringPatch
	ExcludeType   StringPatch
	Proxy         StringPatch
	HealthCheck   HealthCheckPatch
}

type RuleProviderPatch struct {
	Type     StringPatch
	URL      StringPatch
	Behavior StringPatch
	Format   StringPatch
	Path     StringPatch
	Interval IntPatch
}

func DecodeProxyProviderPatch(raw map[string]json.RawMessage) (ProxyProviderPatch, error) {
	var p ProxyProviderPatch
	var err error
	if p.Name, err = decodeStringField(raw, "name"); err != nil {
		return p, err
	}
	if p.Type, err = decodeStringField(raw, "type"); err != nil {
		return p, err
	}
	if p.URL, err = decodeStringField(raw, "url"); err != nil {
		return p, err
	}
	if p.Path, err = decodeStringField(raw, "path"); err != nil {
		return p, err
	}
	if p.Interval, err = decodeIntField(raw, "interval"); err != nil {
		return p, err
	}
	if p.Filter, err = decodeStringField(raw, "filter"); err != nil {
		return p, err
	}
	if p.ExcludeFilter, err = decodeStringField(raw, "exclude_filter"); err != nil {
		return p, err
	}
	if p.ExcludeType, err = decodeStringField(raw, "exclude_type"); err != nil {
		return p, err
	}
	if p.Proxy, err = decodeStringField(raw, "proxy"); err != nil {
		return p, err
	}
	if value, ok := raw["health_check"]; ok {
		p.HealthCheck, err = decodeHealthCheckPatch(value)
	}
	return p, err
}

// ProxyProviderFromPatch builds a new provider record for POST.
func ProxyProviderFromPatch(p ProxyProviderPatch) ProxyProviderEntry {
	entry := ProxyProviderEntry{Type: "http"}
	if p.Name.Present && !p.Name.Null {
		entry.Name = p.Name.Value
	}
	if p.Type.Present && !p.Type.Null && p.Type.Value != "" {
		entry.Type = p.Type.Value
	}
	if p.URL.Present && !p.URL.Null {
		entry.URL = p.URL.Value
	}
	if p.Path.Present && !p.Path.Null {
		entry.Path = p.Path.Value
	}
	if p.Interval.Present && !p.Interval.Null {
		entry.Interval = p.Interval.Value
	}
	if p.Filter.Present && !p.Filter.Null {
		entry.Filter = p.Filter.Value
	}
	if p.ExcludeFilter.Present && !p.ExcludeFilter.Null {
		entry.ExcludeFilter = p.ExcludeFilter.Value
	}
	if p.ExcludeType.Present && !p.ExcludeType.Null {
		entry.ExcludeType = p.ExcludeType.Value
	}
	if p.Proxy.Present && !p.Proxy.Null {
		entry.Proxy = p.Proxy.Value
	}
	if p.HealthCheck.Present && !p.HealthCheck.Null {
		hc := &HealthCheckConfig{}
		if p.HealthCheck.Enable.Present && !p.HealthCheck.Enable.Null {
			hc.Enable = p.HealthCheck.Enable.Value
		}
		if p.HealthCheck.URL.Present && !p.HealthCheck.URL.Null {
			hc.URL = p.HealthCheck.URL.Value
		}
		if p.HealthCheck.Interval.Present && !p.HealthCheck.Interval.Null {
			hc.Interval = p.HealthCheck.Interval.Value
		}
		if p.HealthCheck.Timeout.Present && !p.HealthCheck.Timeout.Null {
			hc.Timeout = p.HealthCheck.Timeout.Value
		}
		if p.HealthCheck.Lazy.Present && !p.HealthCheck.Lazy.Null {
			lazy := p.HealthCheck.Lazy.Value
			hc.Lazy = &lazy
		}
		if p.HealthCheck.ExpectedStatus.Present && !p.HealthCheck.ExpectedStatus.Null {
			hc.ExpectedStatus = p.HealthCheck.ExpectedStatus.Value
		}
		entry.HealthCheck = hc
	}
	return entry
}

func decodeStringField(raw map[string]json.RawMessage, key string) (StringPatch, error) {
	value, ok := raw[key]
	if !ok {
		return StringPatch{}, nil
	}
	return decodeStringValue(value, key)
}

func decodeStringValue(value json.RawMessage, key string) (StringPatch, error) {
	if isJSONNull(value) {
		return StringPatch{Present: true, Null: true}, nil
	}
	var s string
	if err := json.Unmarshal(value, &s); err != nil {
		return StringPatch{}, fmt.Errorf("%s must be a string", key)
	}
	return StringPatch{Present: true, Value: s}, nil
}

func decodeExpectedStatusValue(value json.RawMessage) (StringPatch, error) {
	if isJSONNull(value) {
		return StringPatch{Present: true, Null: true}, nil
	}
	trimmed := bytes.TrimSpace(value)
	var status string
	if len(trimmed) > 0 && trimmed[0] == '"' {
		if err := json.Unmarshal(trimmed, &status); err != nil {
			return StringPatch{}, fmt.Errorf("expected_status must be a string or integer")
		}
	} else {
		var number json.Number
		if err := json.Unmarshal(trimmed, &number); err != nil {
			return StringPatch{}, fmt.Errorf("expected_status must be a string or integer")
		}
		status = number.String()
	}
	status = strings.TrimSpace(status)
	if err := ValidateExpectedStatus(status); err != nil {
		return StringPatch{}, err
	}
	return StringPatch{Present: true, Value: status}, nil
}

func decodeIntField(raw map[string]json.RawMessage, key string) (IntPatch, error) {
	value, ok := raw[key]
	if !ok {
		return IntPatch{}, nil
	}
	if isJSONNull(value) {
		return IntPatch{Present: true, Null: true}, nil
	}
	var n int
	if err := json.Unmarshal(value, &n); err != nil {
		return IntPatch{}, fmt.Errorf("%s must be an integer", key)
	}
	return IntPatch{Present: true, Value: n}, nil
}

func decodeBoolField(raw map[string]json.RawMessage, key string) (BoolPatch, error) {
	value, ok := raw[key]
	if !ok {
		return BoolPatch{}, nil
	}
	if isJSONNull(value) {
		return BoolPatch{Present: true, Null: true}, nil
	}
	var b bool
	if err := json.Unmarshal(value, &b); err != nil {
		return BoolPatch{}, fmt.Errorf("%s must be a boolean", key)
	}
	return BoolPatch{Present: true, Value: b}, nil
}

func decodeHealthCheckPatch(value json.RawMessage) (HealthCheckPatch, error) {
	var p HealthCheckPatch
	if isJSONNull(value) {
		return HealthCheckPatch{Present: true, Null: true}, nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(value, &raw); err != nil {
		return p, fmt.Errorf("health_check must be an object or null")
	}
	p.Present = true
	var err error
	if p.Enable, err = decodeBoolField(raw, "enable"); err != nil {
		return p, err
	}
	if p.URL, err = decodeStringField(raw, "url"); err != nil {
		return p, err
	}
	if p.Interval, err = decodeIntField(raw, "interval"); err != nil {
		return p, err
	}
	if p.Timeout, err = decodeIntField(raw, "timeout"); err != nil {
		return p, err
	}
	if p.Lazy, err = decodeBoolField(raw, "lazy"); err != nil {
		return p, err
	}
	if value, ok := raw["expected_status"]; ok {
		p.ExpectedStatus, err = decodeExpectedStatusValue(value)
	}
	return p, err
}

func isJSONNull(value json.RawMessage) bool {
	return string(bytes.TrimSpace(value)) == "null"
}

func healthCheckPatchEmpty(p HealthCheckPatch) bool {
	return !p.Enable.Present && !p.URL.Present && !p.Interval.Present && !p.Timeout.Present && !p.Lazy.Present && !p.ExpectedStatus.Present
}

func healthCheckPatchAddsBlock(p HealthCheckPatch) bool {
	return (p.Enable.Present && !p.Enable.Null) ||
		(p.URL.Present && !p.URL.Null && p.URL.Value != "") ||
		(p.Interval.Present && !p.Interval.Null) ||
		(p.Timeout.Present && !p.Timeout.Null) ||
		(p.Lazy.Present && !p.Lazy.Null) ||
		(p.ExpectedStatus.Present && !p.ExpectedStatus.Null && p.ExpectedStatus.Value != "")
}

// OverlayProxyProvider merges a presence-aware patch into a current record.
func OverlayProxyProvider(current ProxyProviderEntry, patch ProxyProviderPatch) ProxyProviderEntry {
	entry := current
	if patch.Name.Present && !patch.Name.Null && patch.Name.Value != "" {
		entry.Name = patch.Name.Value
	}
	if patch.Type.Present && !patch.Type.Null && patch.Type.Value != "" {
		entry.Type = patch.Type.Value
	}
	if patch.URL.Present && !patch.URL.Null && patch.URL.Value != "" {
		entry.URL = patch.URL.Value
	}
	if patch.Path.Present && !patch.Path.Null && patch.Path.Value != "" {
		entry.Path = patch.Path.Value
	}
	if patch.Interval.Present && !patch.Interval.Null {
		entry.Interval = patch.Interval.Value
	}
	if patch.Filter.Present && !patch.Filter.Null {
		entry.Filter = patch.Filter.Value
	}
	if patch.ExcludeFilter.Present && !patch.ExcludeFilter.Null {
		entry.ExcludeFilter = patch.ExcludeFilter.Value
	}
	if patch.ExcludeType.Present && !patch.ExcludeType.Null {
		entry.ExcludeType = patch.ExcludeType.Value
	}
	if patch.Proxy.Present && !patch.Proxy.Null {
		entry.Proxy = patch.Proxy.Value
	}
	if patch.HealthCheck.Present && !patch.HealthCheck.Null && !healthCheckPatchEmpty(patch.HealthCheck) {
		if current.HealthCheck != nil || healthCheckPatchAddsBlock(patch.HealthCheck) {
			hc := HealthCheckConfig{}
			if current.HealthCheck != nil {
				hc = *current.HealthCheck
			}
			hp := patch.HealthCheck
			if hp.Enable.Present && !hp.Enable.Null {
				hc.Enable = hp.Enable.Value
			}
			if hp.URL.Present && !hp.URL.Null && hp.URL.Value != "" {
				hc.URL = hp.URL.Value
			}
			if hp.Interval.Present && !hp.Interval.Null {
				hc.Interval = hp.Interval.Value
			}
			if hp.Timeout.Present && !hp.Timeout.Null {
				hc.Timeout = hp.Timeout.Value
			}
			if hp.Lazy.Present && !hp.Lazy.Null {
				lazy := hp.Lazy.Value
				hc.Lazy = &lazy
			}
			if hp.ExpectedStatus.Present && !hp.ExpectedStatus.Null {
				hc.ExpectedStatus = hp.ExpectedStatus.Value
			}
			entry.HealthCheck = &hc
		}
	}
	return entry
}

func (e *YAMLEditor) PatchProxyProvider(name string, patch ProxyProviderPatch) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	section := e.readSection("proxy-providers")
	if section == nil || section.Kind != yaml.MappingNode {
		return fmt.Errorf("proxy-providers section not found")
	}

	idx := -1
	for i := 0; i+1 < len(section.Content); i += 2 {
		if strings.EqualFold(section.Content[i].Value, name) {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("proxy-provider %q not found", name)
	}

	value := section.Content[idx+1]
	if value.Kind != yaml.MappingNode {
		return fmt.Errorf("proxy-provider %q is not a mapping", name)
	}

	current := ProxyProviderEntry{Name: section.Content[idx].Value}
	if err := value.Decode(&current); err != nil {
		return fmt.Errorf("decode proxy-provider %q: %w", name, err)
	}
	effective := OverlayProxyProvider(current, patch)
	effective.Name = strings.TrimSpace(effective.Name)
	if err := ValidateProxyProvider(effective); err != nil {
		return err
	}
	if patch.Name.Present && !patch.Name.Null && effective.Name != section.Content[idx].Value {
		for i := 0; i+1 < len(section.Content); i += 2 {
			if i != idx && strings.EqualFold(section.Content[i].Value, effective.Name) {
				return fmt.Errorf("proxy-provider %q already exists", effective.Name)
			}
		}
	}

	if patch.Name.Present && !patch.Name.Null && strings.TrimSpace(patch.Name.Value) != "" {
		section.Content[idx].Value = strings.TrimSpace(patch.Name.Value)
	}
	applyStringPatch(value, "type", patch.Type, false)
	applyStringPatch(value, "url", patch.URL, false)
	applyStringPatch(value, "path", patch.Path, false)
	applyIntPatch(value, "interval", patch.Interval)
	applyStringPatch(value, "filter", patch.Filter, true)
	applyStringPatch(value, "exclude-filter", patch.ExcludeFilter, true)
	applyStringPatch(value, "exclude-type", patch.ExcludeType, true)
	applyStringPatch(value, "proxy", patch.Proxy, true)
	applyHealthCheckPatch(value, patch.HealthCheck)
	return nil
}

func (e *YAMLEditor) PatchRuleProvider(name string, patch RuleProviderPatch) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	section := e.readSection("rule-providers")
	if section == nil || section.Kind != yaml.MappingNode {
		return fmt.Errorf("rule-providers section not found")
	}

	idx := -1
	for i := 0; i+1 < len(section.Content); i += 2 {
		if section.Content[i].Value == name {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("rule-provider %q not found", name)
	}

	value := section.Content[idx+1]
	if value.Kind != yaml.MappingNode {
		return fmt.Errorf("rule-provider %q is not a mapping", name)
	}

	effective := ruleProviderEntryFromNode(section.Content[idx], value)
	if patch.Type.Present && !patch.Type.Null && patch.Type.Value != "" {
		effective.Type = patch.Type.Value
	}
	if patch.URL.Present && !patch.URL.Null && patch.URL.Value != "" {
		effective.URL = patch.URL.Value
	}
	if patch.Behavior.Present && !patch.Behavior.Null && patch.Behavior.Value != "" {
		effective.Behavior = patch.Behavior.Value
	}
	if patch.Format.Present && !patch.Format.Null && patch.Format.Value != "" {
		effective.Format = patch.Format.Value
		effective.ExplicitFormat = true
	}
	if patch.Path.Present && !patch.Path.Null && patch.Path.Value != "" {
		effective.Path = patch.Path.Value
	}
	if patch.Interval.Present && !patch.Interval.Null {
		effective.Interval = patch.Interval.Value
	}
	if err := ValidateRuleProvider(effective); err != nil {
		return err
	}

	applyStringPatch(value, "type", patch.Type, false)
	applyStringPatch(value, "url", patch.URL, false)
	applyStringPatch(value, "behavior", patch.Behavior, false)
	applyStringPatch(value, "format", patch.Format, false)
	applyStringPatch(value, "path", patch.Path, false)
	applyIntPatch(value, "interval", patch.Interval)
	return nil
}

func applyStringPatch(mapping *yaml.Node, key string, patch StringPatch, clearOnEmpty bool) {
	if !patch.Present || patch.Null {
		return
	}
	if patch.Value == "" {
		if clearOnEmpty {
			deleteMappingKey(mapping, key)
		}
		return
	}
	setMappingScalar(mapping, key, "!!str", patch.Value)
}

func applyIntPatch(mapping *yaml.Node, key string, patch IntPatch) {
	if !patch.Present || patch.Null {
		return
	}
	setMappingScalar(mapping, key, "!!int", fmt.Sprintf("%d", patch.Value))
}

func applyHealthCheckPatch(mapping *yaml.Node, patch HealthCheckPatch) {
	if !patch.Present || patch.Null || healthCheckPatchEmpty(patch) {
		return
	}
	value, _ := mappingValue(mapping, "health-check")
	if value == nil || value.Kind != yaml.MappingNode {
		if !healthCheckPatchAddsBlock(patch) {
			return
		}
		next := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		if value != nil {
			next.HeadComment = value.HeadComment
			next.LineComment = value.LineComment
			next.FootComment = value.FootComment
		}
		setMappingNode(mapping, "health-check", next)
		value = next
	}
	if patch.Enable.Present && !patch.Enable.Null {
		setMappingScalar(value, "enable", "!!bool", fmt.Sprintf("%t", patch.Enable.Value))
	}
	if patch.URL.Present && !patch.URL.Null && patch.URL.Value != "" {
		setMappingScalar(value, "url", "!!str", patch.URL.Value)
	}
	if patch.Interval.Present && !patch.Interval.Null {
		setMappingScalar(value, "interval", "!!int", fmt.Sprintf("%d", patch.Interval.Value))
	}
	if patch.Timeout.Present && !patch.Timeout.Null {
		setMappingScalar(value, "timeout", "!!int", fmt.Sprintf("%d", patch.Timeout.Value))
	}
	if patch.Lazy.Present && !patch.Lazy.Null {
		setMappingScalar(value, "lazy", "!!bool", fmt.Sprintf("%t", patch.Lazy.Value))
	}
	if patch.ExpectedStatus.Present && !patch.ExpectedStatus.Null {
		if patch.ExpectedStatus.Value == "" {
			deleteMappingKey(value, "expected-status")
		} else {
			setMappingScalar(value, "expected-status", "!!str", patch.ExpectedStatus.Value)
		}
	}
}

func mappingValue(mapping *yaml.Node, key string) (*yaml.Node, int) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1], i
		}
	}
	return nil, -1
}

func setMappingScalar(mapping *yaml.Node, key, tag, value string) {
	if current, _ := mappingValue(mapping, key); current != nil {
		current.Kind = yaml.ScalarNode
		current.Tag = tag
		current.Value = value
		current.Style = 0
		current.Content = nil
		return
	}
	mapping.Content = append(mapping.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: value},
	)
}

func setMappingNode(mapping *yaml.Node, key string, node *yaml.Node) {
	if _, idx := mappingValue(mapping, key); idx >= 0 {
		mapping.Content[idx+1] = node
		return
	}
	mapping.Content = append(mapping.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		node,
	)
}

func deleteMappingKey(mapping *yaml.Node, key string) {
	if _, idx := mappingValue(mapping, key); idx >= 0 {
		mapping.Content = append(mapping.Content[:idx], mapping.Content[idx+2:]...)
	}
}
