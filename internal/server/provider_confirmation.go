package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type providerID struct{ endpoint, name string }

type providerConfig struct {
	definitions map[providerID]map[string]any
	references  map[providerID]map[string]int
}

var ruleSetReference = regexp.MustCompile(`(?i)(?:^|\()\s*RULE-SET\s*,\s*([^,()]+)`)

func readProviderConfig(data []byte, mode string) (providerConfig, error) {
	var file struct {
		Rules          []string                  `yaml:"rules"`
		NikkiRules     []string                  `yaml:"nikki-rules"`
		Groups         []map[string]any          `yaml:"proxy-groups"`
		NikkiGroups    []map[string]any          `yaml:"nikki-proxy-groups"`
		RuleProviders  map[string]map[string]any `yaml:"rule-providers"`
		ProxyProviders map[string]map[string]any `yaml:"proxy-providers"`
	}
	if err := yaml.Unmarshal(data, &file); err != nil {
		return providerConfig{}, fmt.Errorf("cannot read provider configuration")
	}
	cfg := providerConfig{map[providerID]map[string]any{}, map[providerID]map[string]int{}}
	for name, def := range file.RuleProviders {
		cfg.definitions[providerID{"rules", name}] = def
	}
	for name, def := range file.ProxyProviders {
		cfg.definitions[providerID{"proxies", name}] = def
	}
	addReference := func(id providerID, route string) {
		if cfg.references[id] == nil {
			cfg.references[id] = map[string]int{}
		}
		cfg.references[id][route]++
	}
	rules, groups := file.Rules, file.Groups
	if mode == "nikki" {
		rules, groups = file.NikkiRules, file.NikkiGroups
	}
	for _, rule := range rules {
		for _, match := range ruleSetReference.FindAllStringSubmatch(rule, -1) {
			addReference(providerID{"rules", strings.TrimSpace(match[1])}, rule)
		}
	}
	for _, group := range groups {
		// Include changes to selection settings even when the group's use list stays the same.
		route, err := yaml.Marshal(group)
		if err != nil {
			return providerConfig{}, fmt.Errorf("cannot read proxy group dependencies")
		}
		providers := map[string]bool{}
		if uses, ok := group["use"].([]any); ok {
			for _, value := range uses {
				if name, ok := value.(string); ok {
					providers[name] = true
				}
			}
		}
		if group["include-all"] == true || group["include-all-providers"] == true {
			for name := range file.ProxyProviders {
				providers[name] = true
			}
		}
		for name := range providers {
			addReference(providerID{"proxies", name}, string(route))
		}
	}
	return cfg, nil
}

type providerCheck struct {
	id        providerID
	def       map[string]any
	previous  map[string]any
	fileMtime time.Time
	absent    bool
	changed   bool
}

func providerChecks(before, after providerConfig) []providerCheck {
	checks := map[providerID]providerCheck{}
	for id, old := range before.definitions {
		if _, exists := after.definitions[id]; !exists {
			checks[id] = providerCheck{id: id, absent: true}
		} else if !reflect.DeepEqual(old, after.definitions[id]) {
			checks[id] = providerCheck{id: id, def: after.definitions[id], previous: old, changed: true}
		}
	}
	for id, def := range after.definitions {
		if _, exists := before.definitions[id]; !exists {
			checks[id] = providerCheck{id: id, def: def}
		}
	}
	for id, references := range after.references {
		if _, exists := checks[id]; exists {
			continue
		}
		for route, count := range references {
			if count > before.references[id][route] {
				checks[id] = providerCheck{id: id, def: after.definitions[id]}
				break
			}
		}
	}
	result := make([]providerCheck, 0, len(checks))
	for _, check := range checks {
		result = append(result, check)
	}
	slices.SortFunc(result, func(a, b providerCheck) int {
		if order := strings.Compare(a.id.endpoint, b.id.endpoint); order != 0 {
			return order
		}
		return strings.Compare(a.id.name, b.id.name)
	})
	return result
}

type controllerProvider struct {
	Name, Type, VehicleType, Behavior, Format, TestURL, ExpectedStatus string
	UpdatedAt                                                          time.Time
	RuleCount                                                          int
	Payload                                                            []string
	Proxies                                                            []struct{ Name string }
}

func (check providerCheck) confirmed(providers map[string]json.RawMessage, started time.Time) bool {
	data, exists := providers[check.id.name]
	if check.absent {
		return !exists
	}
	var p controllerProvider
	if !exists || json.Unmarshal(data, &p) != nil {
		return false
	}
	kind := "Rule"
	if check.id.endpoint == "proxies" {
		kind = "Proxy"
	}
	if p.Name != check.id.name || !strings.EqualFold(p.Type, kind) {
		return false
	}
	vehicle, _ := check.def["type"].(string)
	if vehicle != "" && !strings.EqualFold(vehicle, p.VehicleType) {
		return false
	}
	switch strings.ToLower(p.VehicleType) {
	case "http", "file", "inline":
	default:
		return false
	}
	if p.UpdatedAt.IsZero() {
		return false
	}
	if check.changed && p.UpdatedAt.Before(started) {
		// File providers report the data file mtime, not when the core loaded it.
		// Different visible metadata or a disambiguated rooted file stamp can
		// prove the new definition even when the file itself predates the apply.
		if !strings.EqualFold(vehicle, "file") || !check.provesFileDefinition(p) {
			return false
		}
	}

	if check.id.endpoint == "rules" {
		behavior, _ := check.def["behavior"].(string)
		format, _ := check.def["format"].(string)
		if format == "" && check.def != nil && !strings.EqualFold(p.VehicleType, "inline") {
			format = "yaml"
		}
		if strings.EqualFold(vehicle, "inline") {
			payload, ok := check.def["payload"].([]any)
			if !ok || len(payload) == 0 || len(p.Payload) != len(payload) || p.RuleCount != len(payload) || !strings.EqualFold(behavior, p.Behavior) {
				return false
			}
			for i, raw := range payload {
				rule, ok := raw.(string)
				if !ok || rule != p.Payload[i] {
					return false
				}
			}
			return true
		}

		return p.RuleCount > 0 && (behavior == "" || strings.EqualFold(behavior, p.Behavior)) &&
			(format == "" || matchesControllerRuleFormat(format, p.Format))
	}
	if hc, ok := check.def["health-check"].(map[string]any); ok && hc["enable"] == true {
		if url, ok := hc["url"].(string); ok && url != p.TestURL {
			return false
		}
		if expected := hc["expected-status"]; expected != nil && fmt.Sprint(expected) != p.ExpectedStatus {
			return false
		}
	}
	return len(p.Proxies) > 0 && p.Proxies[0].Name != ""
}

func (check providerCheck) provesFileDefinition(p controllerProvider) bool {
	oldType, _ := check.previous["type"].(string)
	if oldType != "" && !strings.EqualFold(oldType, p.VehicleType) {
		return true
	}
	if check.id.endpoint != "rules" {
		return false
	}
	oldBehavior, _ := check.previous["behavior"].(string)
	newBehavior, _ := check.def["behavior"].(string)
	if oldBehavior != "" && newBehavior != "" && !strings.EqualFold(oldBehavior, newBehavior) && strings.EqualFold(newBehavior, p.Behavior) {
		return true
	}
	oldFormat, _ := check.previous["format"].(string)
	newFormat, _ := check.def["format"].(string)
	if oldFormat == "" {
		oldFormat = "yaml"
	}
	if newFormat == "" {
		newFormat = "yaml"
	}
	if !strings.EqualFold(oldFormat, newFormat) && matchesControllerRuleFormat(newFormat, p.Format) {
		return true
	}
	return !check.fileMtime.IsZero() && check.fileMtime.Equal(p.UpdatedAt)
}

func (s *Server) fileProviderStamp(check providerCheck) time.Time {
	if !check.changed || check.id.endpoint != "rules" || check.def["type"] != "file" || check.previous["type"] != "file" {
		return time.Time{}
	}
	oldPath, _ := check.previous["path"].(string)
	newPath, _ := check.def["path"].(string)
	oldKey, oldErr := s.ruleCacheKey(oldPath)
	newKey, newErr := s.ruleCacheKey(newPath)
	if oldErr != nil || newErr != nil || oldKey == newKey {
		return time.Time{}
	}
	root, err := s.openRuleCache()
	if err != nil {
		return time.Time{}
	}
	defer root.Close()
	original, e1 := root.Stat(oldKey)
	candidate, e2 := root.Stat(newKey)
	if e1 != nil || e2 != nil || !original.Mode().IsRegular() || !candidate.Mode().IsRegular() || os.SameFile(original, candidate) || original.ModTime().Equal(candidate.ModTime()) {
		return time.Time{}
	}
	return candidate.ModTime()
}

const providerConfirmationTimeout = 3 * time.Second

func (s *Server) waitForProviders(ctx context.Context, checks []providerCheck, started time.Time) error {
	checks = slices.Clone(checks)
	for i := range checks {
		checks[i].fileMtime = s.fileProviderStamp(checks[i])
	}
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		var pending []string
		for i := 0; i < len(checks); {
			endpoint := checks[i].id.endpoint
			providers := s.controllerProviders(ctx, endpoint)
			for ; i < len(checks) && checks[i].id.endpoint == endpoint; i++ {
				check := checks[i]
				if providers == nil || !check.confirmed(providers, started) {
					pending = append(pending, fmt.Sprintf("%s/%q", endpoint, check.id.name))
				}
			}
		}
		if len(pending) == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("apply unconfirmed: Mihomo could not confirm provider state for %s", strings.Join(pending, ", "))
		case <-ticker.C:
		}
	}
}

func (s *Server) controllerProviders(ctx context.Context, endpoint string) map[string]json.RawMessage {
	req, err := s.operationConnection(ctx).request(ctx, http.MethodGet, "/providers/"+endpoint, nil)
	if err != nil {
		return nil
	}
	resp, err := s.controllerDo(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	const maxResponse = 4 << 20
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(b) > maxResponse {
		return nil
	}
	var result struct{ Providers map[string]json.RawMessage }
	if err := json.Unmarshal(b, &result); err != nil {
		return nil
	}
	return result.Providers
}
