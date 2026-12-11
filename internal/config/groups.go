package config

import (
	"fmt"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

type ProxyGroupEntry struct {
	Name                string   `json:"name" yaml:"name"`
	Type                string   `json:"type" yaml:"type"`
	Proxies             []string `json:"proxies,omitempty" yaml:"proxies,omitempty"`
	Use                 []string `json:"use,omitempty" yaml:"use,omitempty"`
	URL                 string   `json:"url,omitempty" yaml:"url,omitempty"`
	Interval            int      `json:"interval,omitempty" yaml:"interval,omitempty"`
	Tolerance           *int     `json:"tolerance,omitempty" yaml:"tolerance,omitempty"`
	IncludeAll          *bool    `json:"include_all,omitempty" yaml:"include-all,omitempty"`
	IncludeAllProxies   *bool    `json:"include_all_proxies,omitempty" yaml:"include-all-proxies,omitempty"`
	IncludeAllProviders *bool    `json:"include_all_providers,omitempty" yaml:"include-all-providers,omitempty"`
	Lazy                *bool    `json:"lazy,omitempty" yaml:"lazy,omitempty"`
	Strategy            string   `json:"strategy,omitempty" yaml:"strategy,omitempty"`
	DisableUDP          *bool    `json:"disable_udp,omitempty" yaml:"disable-udp,omitempty"`
	Filter              string   `json:"filter,omitempty" yaml:"filter,omitempty"`
	ExcludeFilter       string   `json:"exclude_filter,omitempty" yaml:"exclude-filter,omitempty"`
}

func (e *YAMLEditor) GetProxyGroupEntries() []ProxyGroupEntry {
	e.mu.RLock()
	defer e.mu.RUnlock()

	section := e.readSection("proxy-groups")
	if section == nil || section.Kind != yaml.SequenceNode {
		return nil
	}

	var entries []ProxyGroupEntry
	for _, item := range section.Content {
		if item.Kind == yaml.MappingNode {
			var entry ProxyGroupEntry
			// Decode using yaml.Node directly
			if err := item.Decode(&entry); err == nil && entry.Name != "" {
				entries = append(entries, entry)
			}
		}
	}
	return entries
}

func (e *YAMLEditor) GetDiscoveredProxies() []string {
	e.mu.RLock()
	defer e.mu.RUnlock()

	var names []string
	seen := make(map[string]bool)

	// 1. Built-in proxies
	appendUniqueProxy(&names, seen, "DIRECT")
	appendUniqueProxy(&names, seen, "REJECT")
	appendUniqueProxy(&names, seen, "GLOBAL")

	// 2. Individual proxies defined in "proxies"
	if pSec := e.readSection("proxies"); pSec != nil && pSec.Kind == yaml.SequenceNode {
		for _, item := range pSec.Content {
			if item.Kind == yaml.MappingNode {
				for j := 0; j+1 < len(item.Content); j += 2 {
					if item.Content[j].Value == "name" && item.Content[j+1].Kind == yaml.ScalarNode {
						appendUniqueProxy(&names, seen, item.Content[j+1].Value)
						break
					}
				}
			}
		}
	}

	// 3. Proxy groups
	if gSec := e.readSection("proxy-groups"); gSec != nil && gSec.Kind == yaml.SequenceNode {
		for _, item := range gSec.Content {
			if item.Kind == yaml.MappingNode {
				for j := 0; j+1 < len(item.Content); j += 2 {
					if item.Content[j].Value == "name" && item.Content[j+1].Kind == yaml.ScalarNode {
						appendUniqueProxy(&names, seen, item.Content[j+1].Value)
						break
					}
				}
			}
		}
	}

	return names
}

func appendUniqueProxy(names *[]string, seen map[string]bool, n string) {
	n = strings.TrimSpace(n)
	if n != "" && !seen[strings.ToLower(n)] {
		seen[strings.ToLower(n)] = true
		*names = append(*names, n)
	}
}

// Nil fields, including JSON null, do not change stored keys.
type ProxyGroupPatch struct {
	Name                *string   `json:"name" yaml:"name,omitempty"`
	Type                *string   `json:"type" yaml:"type,omitempty"`
	Proxies             *[]string `json:"proxies" yaml:"proxies,omitempty"`
	Use                 *[]string `json:"use" yaml:"use,omitempty"`
	URL                 *string   `json:"url" yaml:"url,omitempty"`
	Interval            *int      `json:"interval" yaml:"interval,omitempty"`
	Tolerance           *int      `json:"tolerance" yaml:"tolerance,omitempty"`
	IncludeAll          *bool     `json:"include_all" yaml:"include-all,omitempty"`
	IncludeAllProxies   *bool     `json:"include_all_proxies" yaml:"include-all-proxies,omitempty"`
	IncludeAllProviders *bool     `json:"include_all_providers" yaml:"include-all-providers,omitempty"`
	Lazy                *bool     `json:"lazy" yaml:"lazy,omitempty"`
	Strategy            *string   `json:"strategy" yaml:"strategy,omitempty"`
	DisableUDP          *bool     `json:"disable_udp" yaml:"disable-udp,omitempty"`
	Filter              *string   `json:"filter" yaml:"filter,omitempty"`
	ExcludeFilter       *string   `json:"exclude_filter" yaml:"exclude-filter,omitempty"`
}

func findGroup(section *yaml.Node, name string) *yaml.Node {
	for _, item := range section.Content {
		if item.Kind == yaml.MappingNode {
			if node, _ := mappingValue(item, "name"); node != nil && strings.EqualFold(node.Value, name) {
				return item
			}
		}
	}
	return nil
}

func (e *YAMLEditor) AddProxyGroup(patch ProxyGroupPatch) error {
	_, err := e.patchProxyGroup("", patch)
	return err
}

func (e *YAMLEditor) UpdateProxyGroup(name string, patch ProxyGroupPatch) (bool, error) {
	if name == "" {
		return false, fmt.Errorf("target proxy group name is required")
	}
	return e.patchProxyGroup(name, patch)
}

func (e *YAMLEditor) patchProxyGroup(name string, patch ProxyGroupPatch) (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	section := e.readSection("proxy-groups")
	if section != nil && section.Kind != yaml.SequenceNode {
		return false, fmt.Errorf("proxy-groups must be a sequence")
	}
	var group *yaml.Node
	if name != "" {
		if section != nil {
			group = findGroup(section, name)
		}
		if group == nil {
			return false, fmt.Errorf("proxy group %q not found", name)
		}
	} else {
		if patch.Name == nil {
			return false, fmt.Errorf("proxy group name cannot be empty")
		}
		if patch.Type == nil {
			patch.Type = new("select")
		}
	}
	if patch.Name != nil {
		newName := strings.TrimSpace(*patch.Name)
		if newName == "" {
			return false, fmt.Errorf("proxy group name cannot be empty")
		}
		if section != nil {
			if other := findGroup(section, newName); other != nil && other != group {
				return false, fmt.Errorf("proxy group %q already exists", newName)
			}
		}
		patch.Name = &newName
	}
	if patch.Type != nil {
		typ := strings.TrimSpace(*patch.Type)
		if typ == "" {
			return false, fmt.Errorf("proxy group type cannot be empty")
		}
		patch.Type = &typ
		if strings.EqualFold(typ, "relay") {
			var existing struct{ Type string }
			if group == nil || group.Decode(&existing) != nil || !strings.EqualFold(strings.TrimSpace(existing.Type), "relay") {
				return false, fmt.Errorf("relay is only supported for existing relay groups")
			}
			patch.Type = nil
		}
	}
	if patch.Filter != nil {
		if err := validateMihomoFilter("filter", *patch.Filter); err != nil {
			return false, err
		}
	}
	if patch.ExcludeFilter != nil {
		if err := validateMihomoFilter("exclude-filter", *patch.ExcludeFilter); err != nil {
			return false, err
		}
	}
	var updates yaml.Node
	if err := updates.Encode(patch); err != nil {
		return false, err
	}
	// Only an explicitly cleared optional text field removes a YAML key.
	// Validate and encode the complete patch before mutating either node.
	changed := false
	for _, field := range []struct {
		key   string
		value *string
	}{{"filter", patch.Filter}, {"exclude-filter", patch.ExcludeFilter}} {
		if field.value == nil || *field.value != "" {
			continue
		}
		deleteMappingKey(&updates, field.key)
		if group != nil {
			if _, idx := mappingValue(group, field.key); idx >= 0 {
				deleteMappingKey(group, field.key)
				changed = true
			}
		}
	}
	if group == nil {
		section = e.ensureSection("proxy-groups", yaml.SequenceNode, "!!seq")
		section.Content = append(section.Content, &updates)
		return true, nil
	}
	for i := 0; i < len(updates.Content); i += 2 {
		key, next := updates.Content[i], updates.Content[i+1]
		old, idx := mappingValue(group, key.Value)
		if old == nil {
			group.Content = append(group.Content, key, next)
		} else {
			if !patchGroupValue(old, next) {
				continue
			}
			group.Content[idx+1] = next
		}
		changed = true
	}
	return changed, nil
}

func patchGroupValue(old, next *yaml.Node) bool {
	var before, after any
	if old.Decode(&before) == nil && next.Decode(&after) == nil && reflect.DeepEqual(before, after) {
		return false
	}
	if old.Kind == yaml.SequenceNode && next.Kind == yaml.SequenceNode {
		members := make(map[string][]*yaml.Node)
		for _, item := range old.Content {
			var name string
			if item.Decode(&name) == nil {
				members[name] = append(members[name], item)
			}
		}
		for i, item := range next.Content {
			if retained := members[item.Value]; len(retained) > 0 {
				next.Content[i] = retained[0]
				members[item.Value] = retained[1:]
			}
		}
	}
	next.HeadComment, next.LineComment, next.FootComment = old.HeadComment, old.LineComment, old.FootComment
	if old.Kind == next.Kind {
		next.Anchor = old.Anchor
		if old.ShortTag() == next.ShortTag() {
			next.Style = old.Style
		}
	}
	return true
}

func (e *YAMLEditor) DeleteProxyGroup(name string) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	section := e.readSection("proxy-groups")
	if section == nil || section.Kind != yaml.SequenceNode {
		return fmt.Errorf("proxy-groups section not found")
	}

	var filtered []*yaml.Node
	removed := false
	for _, item := range section.Content {
		matched := false
		if item.Kind == yaml.MappingNode {
			for j := 0; j+1 < len(item.Content); j += 2 {
				if item.Content[j].Value == "name" && strings.EqualFold(item.Content[j+1].Value, name) {
					matched = true
					removed = true
					break
				}
			}
		}
		if !matched {
			filtered = append(filtered, item)
		}
	}

	if !removed {
		return fmt.Errorf("proxy group %q not found", name)
	}

	section.Content = filtered
	return nil
}
