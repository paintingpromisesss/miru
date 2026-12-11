package config

import (
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// RoutingView is a read-only snapshot of the routing-relevant parts of a
// configuration. It is built from YAML nodes so callers can compare a before
// and candidate view without rewriting either source.
type RoutingView struct {
	Origin         string
	Proxies        []RoutingProxy
	Groups         []RoutingGroup
	ProxyProviders []RoutingProxyProvider
	RuleProviders  []RoutingRuleProvider
	Rules          []RoutingRule
	SubRules       []RoutingSubRule
	References     []RoutingReference
	Opaque         []string
}

type RoutingProxy struct {
	Name        string
	Type        string
	DialerProxy string
	Location    string
}

type RoutingGroup struct {
	Name                string
	Type                string
	Proxies             []string
	Use                 []string
	DialerProxy         string
	IncludeAll          bool
	IncludeAllProxies   bool
	IncludeAllProviders bool
	Filter              string
	ExcludeFilter       string
	Strategy            string
	Location            string
}

type RoutingProxyProvider struct {
	Name                string
	Type                string
	Proxy               string
	OverrideDialerProxy string
	Filter              string
	ExcludeFilter       string
	ExcludeType         string
	Location            string
}

type RoutingRuleProvider struct {
	Name     string
	Type     string
	Behavior string
	Format   string
	Location string
}

type RoutingRule struct {
	Text     string
	Location string
}

type RoutingSubRule struct {
	Name     string
	Rules    []string
	Location string
}

// RoutingReference is a recognized reference from one routing element to a
// target, provider or named sub-rule. Namespace says which identity set the
// name must resolve in.
type RoutingReference struct {
	Kind      string
	From      string
	Name      string
	Namespace string
	Location  string
}

const (
	RoutingNamespaceTarget        = "target"
	RoutingNamespaceProxyProvider = "proxy-provider"
	RoutingNamespaceRuleProvider  = "rule-provider"
	RoutingNamespaceSubRule       = "sub-rule"
)

// RoutingIssue reports a routing dependency problem. Keyword is a stable
// comparison key used to suppress defects that already existed before an edit.
type RoutingIssue struct {
	Code      string   `json:"code"`
	Message   string   `json:"message"`
	Locations []string `json:"locations,omitempty"`
	Keyword   string   `json:"-"`
	Count     int      `json:"-"`
}

type RoutingError struct {
	Issues []RoutingIssue
}

func (e *RoutingError) Error() string {
	if e == nil || len(e.Issues) == 0 {
		return ""
	}
	if len(e.Issues) == 1 {
		return e.Issues[0].Message
	}
	parts := make([]string, 0, len(e.Issues))
	for _, issue := range e.Issues {
		parts = append(parts, issue.Message)
	}
	return strings.Join(parts, "; ")
}

// BuildRoutingView parses a document root. mode selects Nikki's prefixed
// editable sections in the same way as YAMLEditor.
func BuildRoutingView(root *yaml.Node, mode, origin string) (*RoutingView, error) {
	if root != nil && root.Kind == yaml.DocumentNode {
		if len(root.Content) == 0 {
			root = nil
		} else {
			root = root.Content[0]
		}
	}
	if root == nil {
		return (&RoutingView{Origin: origin}).Rebuild(), nil
	}
	if root.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("routing view %s: expected a YAML mapping", originLabel(origin))
	}

	view := &RoutingView{Origin: origin}
	if err := view.loadProxies(routingSection(root, "proxies", mode)); err != nil {
		return nil, err
	}
	if err := view.loadGroups(routingSection(root, "proxy-groups", mode)); err != nil {
		return nil, err
	}
	if err := view.loadProxyProviders(routingSection(root, "proxy-providers", mode)); err != nil {
		return nil, err
	}
	if err := view.loadRuleProviders(routingSection(root, "rule-providers", mode)); err != nil {
		return nil, err
	}
	if err := view.loadRules(routingSection(root, "rules", mode)); err != nil {
		return nil, err
	}
	if err := view.loadSubRules(routingSection(root, "sub-rules", mode)); err != nil {
		return nil, err
	}
	return view.Rebuild(), nil
}

// ParseRoutingView builds a routing view straight from file bytes without
// touching an editor or the file.
func ParseRoutingView(data []byte, mode, origin string) (*RoutingView, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("routing view %s: %w", originLabel(origin), err)
	}
	return BuildRoutingView(&root, mode, origin)
}

// RoutingView snapshots the current editor AST without exposing or mutating it.
func (e *YAMLEditor) RoutingView() (*RoutingView, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return BuildRoutingView(e.node, e.mode, e.path)
}

func originLabel(origin string) string {
	if strings.TrimSpace(origin) == "" {
		return "configuration"
	}
	return origin
}

func routingSection(root *yaml.Node, key, mode string) *yaml.Node {
	key = routingSectionKey(key, mode)
	value, _ := mappingValue(root, key)
	return value
}

func routingSectionKey(key, mode string) string {
	if mode == "nikki" && (key == "rules" || key == "proxy-groups" || key == "proxies") {
		return "nikki-" + key
	}
	return key
}

func (v *RoutingView) loadProxies(section *yaml.Node) error {
	if section == nil {
		return nil
	}
	if section.Kind != yaml.SequenceNode {
		return fmt.Errorf("routing view %s: proxies must be a sequence", originLabel(v.Origin))
	}
	for i, item := range section.Content {
		location := fmt.Sprintf("proxies[%d]", i)
		if item.Kind != yaml.MappingNode {
			v.addOpaque(location)
			continue
		}
		name := scalarField(item, "name")
		if strings.TrimSpace(name) == "" {
			v.addOpaque(location)
			continue
		}
		v.Proxies = append(v.Proxies, RoutingProxy{
			Name:        strings.TrimSpace(name),
			Type:        strings.TrimSpace(scalarField(item, "type")),
			DialerProxy: strings.TrimSpace(scalarField(item, "dialer-proxy")),
			Location:    location,
		})
	}
	return nil
}

func (v *RoutingView) loadGroups(section *yaml.Node) error {
	if section == nil {
		return nil
	}
	if section.Kind != yaml.SequenceNode {
		return fmt.Errorf("routing view %s: proxy-groups must be a sequence", originLabel(v.Origin))
	}
	for i, item := range section.Content {
		location := fmt.Sprintf("proxy-groups[%d]", i)
		if item.Kind != yaml.MappingNode {
			v.addOpaque(location)
			continue
		}
		name := strings.TrimSpace(scalarField(item, "name"))
		if name == "" {
			v.addOpaque(location)
			continue
		}
		v.Groups = append(v.Groups, RoutingGroup{
			Name:                name,
			Type:                strings.TrimSpace(scalarField(item, "type")),
			Proxies:             scalarList(item, "proxies"),
			Use:                 scalarList(item, "use"),
			DialerProxy:         strings.TrimSpace(scalarField(item, "dialer-proxy")),
			IncludeAll:          boolField(item, "include-all"),
			IncludeAllProxies:   boolField(item, "include-all-proxies"),
			IncludeAllProviders: boolField(item, "include-all-providers"),
			Filter:              scalarField(item, "filter"),
			ExcludeFilter:       scalarField(item, "exclude-filter"),
			Strategy:            strings.TrimSpace(scalarField(item, "strategy")),
			Location:            location,
		})
	}
	return nil
}

func (v *RoutingView) loadProxyProviders(section *yaml.Node) error {
	if section == nil {
		return nil
	}
	if section.Kind != yaml.MappingNode {
		return fmt.Errorf("routing view %s: proxy-providers must be a mapping", originLabel(v.Origin))
	}
	for i := 0; i+1 < len(section.Content); i += 2 {
		key, value := section.Content[i], section.Content[i+1]
		name := strings.TrimSpace(key.Value)
		location := "proxy-providers." + name
		if name == "" || value.Kind != yaml.MappingNode {
			v.addOpaque(location)
			continue
		}
		overrideDialer := ""
		if override, _ := mappingValue(value, "override"); override != nil && override.Kind == yaml.MappingNode {
			overrideDialer = strings.TrimSpace(scalarField(override, "dialer-proxy"))
		}
		v.ProxyProviders = append(v.ProxyProviders, RoutingProxyProvider{
			Name:                name,
			Type:                strings.TrimSpace(scalarField(value, "type")),
			Proxy:               strings.TrimSpace(scalarField(value, "proxy")),
			OverrideDialerProxy: overrideDialer,
			Filter:              scalarField(value, "filter"),
			ExcludeFilter:       scalarField(value, "exclude-filter"),
			ExcludeType:         strings.TrimSpace(scalarField(value, "exclude-type")),
			Location:            location,
		})
	}
	return nil
}

func (v *RoutingView) loadRuleProviders(section *yaml.Node) error {
	if section == nil {
		return nil
	}
	if section.Kind != yaml.MappingNode {
		return fmt.Errorf("routing view %s: rule-providers must be a mapping", originLabel(v.Origin))
	}
	for i := 0; i+1 < len(section.Content); i += 2 {
		key, value := section.Content[i], section.Content[i+1]
		name := strings.TrimSpace(key.Value)
		location := "rule-providers." + name
		if name == "" || value.Kind != yaml.MappingNode {
			v.addOpaque(location)
			continue
		}
		entry := ruleProviderEntryFromNode(key, value)
		v.RuleProviders = append(v.RuleProviders, RoutingRuleProvider{
			Name:     name,
			Type:     entry.Type,
			Behavior: entry.Behavior,
			Format:   entry.Format,
			Location: location,
		})
	}
	return nil
}

func (v *RoutingView) loadRules(section *yaml.Node) error {
	if section == nil {
		return nil
	}
	if section.Kind != yaml.SequenceNode {
		return fmt.Errorf("routing view %s: rules must be a sequence", originLabel(v.Origin))
	}
	for i, item := range section.Content {
		location := fmt.Sprintf("rules[%d]", i)
		if item.Kind != yaml.ScalarNode {
			v.addOpaque(location)
			continue
		}
		v.Rules = append(v.Rules, RoutingRule{Text: item.Value, Location: location})
	}
	return nil
}

func (v *RoutingView) loadSubRules(section *yaml.Node) error {
	if section == nil {
		return nil
	}
	if section.Kind != yaml.MappingNode {
		return fmt.Errorf("routing view %s: sub-rules must be a mapping", originLabel(v.Origin))
	}
	for i := 0; i+1 < len(section.Content); i += 2 {
		key, value := section.Content[i], section.Content[i+1]
		name := strings.TrimSpace(key.Value)
		location := "sub-rules." + name
		if name == "" || value.Kind != yaml.SequenceNode {
			v.addOpaque(location)
			continue
		}
		sub := RoutingSubRule{Name: name, Location: location}
		for j, item := range value.Content {
			if item.Kind != yaml.ScalarNode {
				v.addOpaque(fmt.Sprintf("%s[%d]", location, j))
				continue
			}
			sub.Rules = append(sub.Rules, item.Value)
		}
		v.SubRules = append(v.SubRules, sub)
	}
	return nil
}

func scalarField(mapping *yaml.Node, key string) string {
	value, _ := mappingValue(mapping, key)
	if value == nil || value.Kind != yaml.ScalarNode {
		return ""
	}
	return value.Value
}

func boolField(mapping *yaml.Node, key string) bool {
	value, _ := mappingValue(mapping, key)
	if value == nil || value.Kind != yaml.ScalarNode {
		return false
	}
	var b bool
	return value.Decode(&b) == nil && b
}

func scalarList(mapping *yaml.Node, key string) []string {
	value, _ := mappingValue(mapping, key)
	if value == nil || value.Kind != yaml.SequenceNode {
		return nil
	}
	var list []string
	for _, item := range value.Content {
		if item.Kind == yaml.ScalarNode {
			list = append(list, strings.TrimSpace(item.Value))
		}
	}
	return list
}

// Rebuild recomputes references and opaque locations after the view's routing
// elements have been assembled or overlaid.
func (v *RoutingView) Rebuild() *RoutingView {
	if v == nil {
		return nil
	}
	loadedOpaque := append([]string(nil), v.Opaque...)
	v.References = nil
	v.Opaque = nil
	for _, location := range loadedOpaque {
		v.addOpaque(location)
	}
	for _, group := range v.Groups {
		for i, member := range group.Proxies {
			v.reference("group-member", group.Name, member, RoutingNamespaceTarget,
				fmt.Sprintf("%s.proxies[%d]", group.Location, i))
		}
		for i, provider := range group.Use {
			v.reference("group-provider", group.Name, provider, RoutingNamespaceProxyProvider,
				fmt.Sprintf("%s.use[%d]", group.Location, i))
		}
		if group.DialerProxy != "" {
			v.reference("group-dialer", group.Name, group.DialerProxy, RoutingNamespaceTarget,
				group.Location+".dialer-proxy")
		}
	}
	for _, proxy := range v.Proxies {
		if proxy.DialerProxy != "" {
			v.reference("proxy-dialer", proxy.Name, proxy.DialerProxy, RoutingNamespaceTarget,
				proxy.Location+".dialer-proxy")
		}
	}
	for _, provider := range v.ProxyProviders {
		if provider.Proxy != "" {
			v.reference("provider-proxy", provider.Name, provider.Proxy, RoutingNamespaceTarget,
				provider.Location+".proxy")
		}
		if provider.OverrideDialerProxy != "" {
			v.reference("provider-dialer", provider.Name, provider.OverrideDialerProxy, RoutingNamespaceTarget,
				provider.Location+".override.dialer-proxy")
		}
	}
	for _, rule := range v.Rules {
		v.parseRule(rule.Text, "rules", rule.Location)
	}
	for _, sub := range v.SubRules {
		for i, rule := range sub.Rules {
			v.parseRule(rule, "sub-rules."+sub.Name, fmt.Sprintf("%s[%d]", sub.Location, i))
		}
	}
	return v
}

func (v *RoutingView) reference(kind, from, name, namespace, location string) {
	name = strings.TrimSpace(name)
	if name == "" {
		v.addOpaque(location)
		return
	}
	v.References = append(v.References, RoutingReference{
		Kind: kind, From: from, Name: name, Namespace: namespace, Location: location,
	})
}

func (v *RoutingView) addOpaque(location string) {
	for _, existing := range v.Opaque {
		if existing == location {
			return
		}
	}
	v.Opaque = append(v.Opaque, location)
}

var targetlessRuleKinds = map[string]bool{
	"NETWORK": true, "DST-PORT": true, "SRC-PORT": true,
	"IN-PORT": true, "IN-TYPE": true, "IN-USER": true, "IN-NAME": true,
	"DSCP": true, "UID": true,
}

var routeRuleKinds = map[string]bool{
	"DOMAIN": true, "DOMAIN-SUFFIX": true, "DOMAIN-KEYWORD": true,
	"DOMAIN-REGEX": true, "DOMAIN-WILDCARD": true, "GEOSITE": true,
	"GEOIP": true, "SRC-GEOIP": true, "IP-CIDR": true, "IP-CIDR6": true,
	"SRC-IP-CIDR": true, "DST-IP-CIDR": true, "IP-SUFFIX": true,
	"SRC-IP-SUFFIX": true, "IP-ASN": true, "SRC-IP-ASN": true,
	"PROCESS-NAME": true, "PROCESS-PATH": true, "PROCESS-NAME-REGEX": true,
	"PROCESS-PATH-REGEX": true,
}

// parseRule follows the existing top-level field parser and walks known nested
// logical predicates. Unknown syntax is recorded as opaque, never as "no
// references".
func (v *RoutingView) parseRule(rule, from, location string) {
	fields := ruleFields(rule)
	if len(fields) == 0 {
		v.addOpaque(location)
		return
	}
	v.parseRuleFields(fields, from, location)
}

func (v *RoutingView) parseRuleFields(fields []string, from, location string) {
	if len(fields) == 0 {
		v.addOpaque(location)
		return
	}
	kind := strings.ToUpper(strings.TrimSpace(fields[0]))
	switch kind {
	case "AND", "OR", "NOT":
		if len(fields) < 2 {
			v.addOpaque(location)
			return
		}
		payload := strings.TrimSpace(fields[1])
		if len(payload) < 2 || payload[0] != '(' || payload[len(payload)-1] != ')' {
			v.addOpaque(location)
			return
		}
		for _, item := range splitQuicItems(payload[1 : len(payload)-1]) {
			item = strings.TrimSpace(item)
			if item == "" {
				continue
			}
			if strings.HasPrefix(item, "(") && strings.HasSuffix(item, ")") {
				v.parseRule(item[1:len(item)-1], from, location)
				continue
			}
			v.parseRule(item, from, location)
		}
		if len(fields) >= 3 {
			v.reference("route-target", from, fields[2], RoutingNamespaceTarget, location)
		}
	case "RULE-SET":
		if len(fields) < 2 {
			v.addOpaque(location)
			return
		}
		v.reference("rule-set", from, fields[1], RoutingNamespaceRuleProvider, location)
		if len(fields) >= 3 {
			v.reference("route-target", from, fields[2], RoutingNamespaceTarget, location)
		}
	case "SUB-RULE":
		if len(fields) < 2 {
			v.addOpaque(location)
			return
		}
		name := strings.TrimSpace(fields[1])
		if strings.HasPrefix(name, "(") && strings.HasSuffix(name, ")") {
			name = strings.TrimSpace(name[1 : len(name)-1])
		}
		v.reference("sub-rule", from, name, RoutingNamespaceSubRule, location)
		if len(fields) >= 3 {
			v.reference("route-target", from, fields[2], RoutingNamespaceTarget, location)
		}
	case "MATCH", "FINAL":
		if len(fields) < 2 {
			v.addOpaque(location)
			return
		}
		v.reference("route-target", from, fields[1], RoutingNamespaceTarget, location)
	default:
		if targetlessRuleKinds[kind] {
			if len(fields) >= 3 {
				v.reference("route-target", from, fields[2], RoutingNamespaceTarget, location)
			}
			return
		}
		if routeRuleKinds[kind] && len(fields) >= 3 {
			v.reference("route-target", from, fields[2], RoutingNamespaceTarget, location)
			return
		}
		v.addOpaque(location)
	}
}

func (g RoutingGroup) RoutingEquivalent(o RoutingGroup) bool {
	return g.Name == o.Name &&
		g.Type == o.Type &&
		equalStrings(g.Proxies, o.Proxies) &&
		equalStrings(g.Use, o.Use) &&
		g.DialerProxy == o.DialerProxy &&
		g.IncludeAll == o.IncludeAll &&
		g.IncludeAllProxies == o.IncludeAllProxies &&
		g.IncludeAllProviders == o.IncludeAllProviders &&
		g.Filter == o.Filter &&
		g.ExcludeFilter == o.ExcludeFilter &&
		g.Strategy == o.Strategy
}

func (p RoutingProxy) RoutingEquivalent(o RoutingProxy) bool {
	return p.Name == o.Name && p.Type == o.Type && p.DialerProxy == o.DialerProxy
}

func (p RoutingProxyProvider) RoutingEquivalent(o RoutingProxyProvider) bool {
	return p.Name == o.Name &&
		p.Type == o.Type &&
		p.Proxy == o.Proxy &&
		p.OverrideDialerProxy == o.OverrideDialerProxy &&
		p.Filter == o.Filter &&
		p.ExcludeFilter == o.ExcludeFilter &&
		p.ExcludeType == o.ExcludeType
}

func (p RoutingRuleProvider) RoutingEquivalent(o RoutingRuleProvider) bool {
	return p.Name == o.Name && p.Type == o.Type && p.Behavior == o.Behavior && p.Format == o.Format
}

func (s RoutingSubRule) RoutingEquivalent(o RoutingSubRule) bool {
	return s.Name == o.Name && equalStrings(s.Rules, o.Rules)
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// RoutingChangeIssues returns only problems introduced by the candidate. A
// pre-existing duplicate, unresolved reference or cycle is not an unrelated
// edit's fault.
func RoutingChangeIssues(before, candidate *RoutingView) []RoutingIssue {
	beforeIssues := routingIssueCounts(before)
	candidateIssues := RoutingIssues(candidate)
	var changed []RoutingIssue
	seen := map[string]bool{}
	for _, issue := range candidateIssues {
		if issue.Count <= beforeIssues[issue.Keyword] {
			continue
		}
		changed = append(changed, issue)
		seen[issue.Keyword] = true
	}
	for _, cycle := range introducedCycles(before, candidate) {
		keyword := "dependency-cycle\x00" + strings.Join(cycle, "\x00")
		if seen[keyword] || beforeIssues[keyword] > 0 {
			continue
		}
		seen[keyword] = true
		changed = append(changed, RoutingIssue{
			Code:      "dependency-cycle",
			Message:   "dependency cycle: " + strings.Join(cycle, " -> "),
			Locations: append([]string(nil), cycle...),
			Keyword:   keyword,
			Count:     1,
		})
	}
	if removed := removedRoutingIdentityNames(before, candidate); len(removed) > 0 {
		for _, location := range candidate.Opaque {
			keyword := "unverifiable-reference\x00" + location
			if seen[keyword] || beforeIssues[keyword] > 0 {
				continue
			}
			seen[keyword] = true
			changed = append(changed, RoutingIssue{
				Code:      "unverifiable-reference",
				Message:   fmt.Sprintf("%s: opaque routing syntax prevents verifying references to removed %s", location, strings.Join(removed, ", ")),
				Locations: []string{location},
				Keyword:   keyword,
				Count:     1,
			})
		}
	}
	sortRoutingIssues(changed)
	return changed
}

// RoutingIdentitiesRemoved reports whether the candidate drops a definition
// that inherited data could still reference.
func RoutingIdentitiesRemoved(before, candidate *RoutingView) bool {
	return len(removedRoutingIdentityNames(before, candidate)) > 0
}

func removedRoutingIdentityNames(before, candidate *RoutingView) []string {
	if before == nil || candidate == nil {
		return nil
	}
	keys := func(view *RoutingView) map[string]string {
		set := map[string]string{}
		for _, proxy := range view.Proxies {
			set["proxy\x00"+proxy.Name] = "proxy " + proxy.Name
		}
		for _, group := range view.Groups {
			set["group\x00"+strings.ToLower(group.Name)] = "group " + group.Name
		}
		for _, provider := range view.ProxyProviders {
			set["proxy-provider\x00"+strings.ToLower(provider.Name)] = "proxy-provider " + provider.Name
		}
		for _, provider := range view.RuleProviders {
			set["rule-provider\x00"+provider.Name] = "rule-provider " + provider.Name
		}
		for _, sub := range view.SubRules {
			set["sub-rule\x00"+sub.Name] = "sub-rule " + sub.Name
		}
		return set
	}
	previous, next := keys(before), keys(candidate)
	var removed []string
	for key, name := range previous {
		if _, ok := next[key]; !ok {
			removed = append(removed, name)
		}
	}
	sort.Strings(removed)
	return removed
}

// ValidateRoutingChange is the error-returning form of RoutingChangeIssues.
func ValidateRoutingChange(before, candidate *RoutingView) error {
	issues := RoutingChangeIssues(before, candidate)
	if len(issues) == 0 {
		return nil
	}
	return &RoutingError{Issues: issues}
}

// RoutingIssues reports all dependency problems in a view.
func RoutingIssues(view *RoutingView) []RoutingIssue {
	if view == nil {
		return nil
	}
	var issues []RoutingIssue

	identityGroups := map[string][]string{}
	for _, proxy := range view.Proxies {
		identityGroups["proxy\x00"+proxy.Name] = append(identityGroups["proxy\x00"+proxy.Name], proxy.Location)
	}
	for _, group := range view.Groups {
		key := "group\x00" + strings.ToLower(group.Name)
		identityGroups[key] = append(identityGroups[key], group.Location)
	}
	for _, provider := range view.ProxyProviders {
		key := "proxy-provider\x00" + strings.ToLower(provider.Name)
		identityGroups[key] = append(identityGroups[key], provider.Location)
	}
	for _, provider := range view.RuleProviders {
		key := "rule-provider\x00" + provider.Name
		identityGroups[key] = append(identityGroups[key], provider.Location)
	}
	for _, sub := range view.SubRules {
		key := "sub-rule\x00" + sub.Name
		identityGroups[key] = append(identityGroups[key], sub.Location)
	}
	for key, locations := range identityGroups {
		if len(locations) < 2 {
			continue
		}
		kind, name, _ := strings.Cut(key, "\x00")
		issues = append(issues, RoutingIssue{
			Code:      "duplicate-identity",
			Message:   fmt.Sprintf("duplicate %s identity %q", kind, name),
			Locations: append([]string(nil), locations...),
			Keyword:   "duplicate-identity\x00" + key,
			Count:     len(locations),
		})
	}

	for _, group := range view.Groups {
		issues = append(issues, duplicateMembers(group, group.Proxies, "proxy", "proxies")...)
		issues = append(issues, duplicateMembers(group, group.Use, "proxy-provider", "use")...)
	}

	routeCounts := map[string][]string{}
	for _, rule := range view.Rules {
		key := normalizeRoutingRule(rule.Text)
		routeCounts[key] = append(routeCounts[key], rule.Location)
	}
	for key, locations := range routeCounts {
		if len(locations) < 2 {
			continue
		}
		issues = append(issues, RoutingIssue{
			Code:      "duplicate-route",
			Message:   fmt.Sprintf("duplicate route %q", key),
			Locations: append([]string(nil), locations...),
			Keyword:   "duplicate-route\x00" + key,
			Count:     len(locations),
		})
	}

	targets, providers, ruleProviders, subRules := view.identities()
	for _, ref := range view.References {
		if !routingReferenceResolves(ref, targets, providers, ruleProviders, subRules) {
			issues = append(issues, RoutingIssue{
				Code:      "unresolved-reference",
				Message:   fmt.Sprintf("%s references unknown %s %q", ref.Location, ref.Namespace, ref.Name),
				Locations: []string{ref.Location},
				Keyword:   "unresolved-reference\x00" + ref.Kind + "\x00" + ref.From + "\x00" + ref.Location + "\x00" + ref.Name,
				Count:     1,
			})
		}
		if routingEdgeReference(ref) && routingSelfReference(ref, view) {
			issues = append(issues, RoutingIssue{
				Code:      "self-reference",
				Message:   fmt.Sprintf("%s self-references %q", ref.Location, ref.Name),
				Locations: []string{ref.Location},
				Keyword:   "self-reference\x00" + ref.Kind + "\x00" + ref.From + "\x00" + ref.Location,
				Count:     1,
			})
		}
	}

	for _, cycle := range view.cycles() {
		issues = append(issues, RoutingIssue{
			Code:      "dependency-cycle",
			Message:   "dependency cycle: " + strings.Join(cycle, " -> "),
			Locations: append([]string(nil), cycle...),
			Keyword:   "dependency-cycle\x00" + strings.Join(cycle, "\x00"),
			Count:     1,
		})
	}

	sortRoutingIssues(issues)
	return issues
}

func duplicateMembers(group RoutingGroup, members []string, namespace, field string) []RoutingIssue {
	locations := map[string][]string{}
	for i, member := range members {
		member = strings.TrimSpace(member)
		if member == "" {
			continue
		}
		locations[member] = append(locations[member], fmt.Sprintf("%s.%s[%d]", group.Location, field, i))
	}
	var issues []RoutingIssue
	for member, found := range locations {
		if len(found) < 2 {
			continue
		}
		issues = append(issues, RoutingIssue{
			Code:      "duplicate-member",
			Message:   fmt.Sprintf("group %q lists %s %q more than once", group.Name, namespace, member),
			Locations: found,
			Keyword:   "duplicate-member\x00" + strings.ToLower(group.Name) + "\x00" + namespace + "\x00" + member,
			Count:     len(found),
		})
	}
	return issues
}

func normalizeRoutingRule(rule string) string {
	fields := ruleFields(rule)
	if len(fields) == 0 {
		return strings.TrimSpace(rule)
	}
	normalized := make([]string, len(fields))
	for i, field := range fields {
		normalized[i] = strings.TrimSpace(field)
	}
	normalized[0] = strings.ToUpper(normalized[0])
	return strings.Join(normalized, ",")
}

func (v *RoutingView) identities() (targets, providers, ruleProviders, subRules map[string]bool) {
	targets = map[string]bool{"DIRECT": true, "REJECT": true, "GLOBAL": true}
	providers = map[string]bool{}
	ruleProviders = map[string]bool{}
	subRules = map[string]bool{}
	for _, proxy := range v.Proxies {
		targets[proxy.Name] = true
	}
	for _, group := range v.Groups {
		targets[group.Name] = true
	}
	for _, provider := range v.ProxyProviders {
		providers[provider.Name] = true
	}
	for _, provider := range v.RuleProviders {
		ruleProviders[provider.Name] = true
	}
	for _, sub := range v.SubRules {
		subRules[sub.Name] = true
	}
	return
}

func routingReferenceResolves(ref RoutingReference, targets, providers, ruleProviders, subRules map[string]bool) bool {
	switch ref.Namespace {
	case RoutingNamespaceTarget:
		if targets[ref.Name] {
			return true
		}
		switch strings.ToUpper(ref.Name) {
		case "DIRECT", "REJECT", "GLOBAL":
			return true
		}
		return false
	case RoutingNamespaceProxyProvider:
		return providers[ref.Name]
	case RoutingNamespaceRuleProvider:
		return ruleProviders[ref.Name]
	case RoutingNamespaceSubRule:
		return subRules[ref.Name]
	}
	return true
}

func routingEdgeReference(ref RoutingReference) bool {
	switch ref.Kind {
	case "group-member", "group-provider", "group-dialer", "proxy-dialer", "provider-proxy", "provider-dialer":
		return true
	}
	return false
}

func routingSelfReference(ref RoutingReference, view *RoutingView) bool {
	from, ok := routingNodeID(ref.Kind, ref.From)
	if !ok {
		return false
	}
	to, ok := routingTargetNodeID(ref, view)
	return ok && from == to
}

// maxRoutingCycles caps representative cycle reporting. One cycle per
// strongly-connected component is enough to reject an edit.
const maxRoutingCycles = 64

// cycles reports representative cycles from a bounded graph walk. A DFS back
// edge is linear in the graph and avoids enumerating every simple path, which
// can grow exponentially in a dense config.
func (v *RoutingView) cycles() [][]string {
	nodes, adjacency := v.routingGraph()
	state := make(map[string]int, len(nodes))
	stack := make([]string, 0, len(nodes))
	positions := make(map[string]int, len(nodes))
	var cycles [][]string
	seen := map[string]bool{}
	var walk func(string) bool
	walk = func(node string) bool {
		state[node] = 1
		positions[node] = len(stack)
		stack = append(stack, node)
		for _, next := range adjacency[node] {
			switch state[next] {
			case 0:
				if walk(next) {
					return true
				}
			case 1:
				cycle := canonicalCycle(append(append([]string(nil), stack[positions[next]:]...), next))
				key := strings.Join(cycle, "\x00")
				if !seen[key] {
					seen[key] = true
					cycles = append(cycles, cycle)
					if len(cycles) >= maxRoutingCycles {
						return true
					}
				}
			}
		}
		stack = stack[:len(stack)-1]
		delete(positions, node)
		state[node] = 2
		return false
	}
	for _, node := range nodes {
		if state[node] != 0 {
			continue
		}
		if walk(node) {
			break
		}
	}
	sort.Slice(cycles, func(i, j int) bool {
		return strings.Join(cycles[i], "\x00") < strings.Join(cycles[j], "\x00")
	})
	return cycles
}

// introducedCycles checks only cycles that pass through an edge added by the
// candidate, so an unrelated legacy cycle is not attributed to this edit.
func introducedCycles(before, candidate *RoutingView) [][]string {
	if before == nil || candidate == nil {
		return nil
	}
	_, beforeAdjacency := before.routingGraph()
	previous := map[string]bool{}
	for from, targets := range beforeAdjacency {
		for _, to := range targets {
			previous[from+"\x00"+to] = true
		}
	}
	nodes, adjacency := candidate.routingGraph()
	var cycles [][]string
	seen := map[string]bool{}
	for _, from := range nodes {
		for _, to := range adjacency[from] {
			if previous[from+"\x00"+to] {
				continue
			}
			path := routingPath(adjacency, to, from)
			if len(path) == 0 {
				continue
			}
			cycle := canonicalCycle(append([]string{from}, path...))
			key := strings.Join(cycle, "\x00")
			if seen[key] {
				continue
			}
			seen[key] = true
			cycles = append(cycles, cycle)
			if len(cycles) >= maxRoutingCycles {
				return cycles
			}
		}
	}
	return cycles
}

func (v *RoutingView) routingGraph() ([]string, map[string][]string) {
	nodeSet := map[string]bool{}
	for _, proxy := range v.Proxies {
		nodeSet["proxy:"+proxy.Name] = true
	}
	for _, group := range v.Groups {
		nodeSet["group:"+group.Name] = true
	}
	for _, provider := range v.ProxyProviders {
		nodeSet["proxy-provider:"+provider.Name] = true
	}
	nodes := make([]string, 0, len(nodeSet))
	for node := range nodeSet {
		nodes = append(nodes, node)
	}
	sort.Strings(nodes)

	adjacency := map[string][]string{}
	seen := map[string]bool{}
	for _, ref := range v.References {
		if !routingEdgeReference(ref) {
			continue
		}
		from, ok := routingNodeID(ref.Kind, ref.From)
		if !ok || !nodeSet[from] {
			continue
		}
		to, ok := routingTargetNodeID(ref, v)
		if !ok || !nodeSet[to] || from == to {
			continue
		}
		key := from + "\x00" + to
		if seen[key] {
			continue
		}
		seen[key] = true
		adjacency[from] = append(adjacency[from], to)
	}
	for from := range adjacency {
		sort.Strings(adjacency[from])
	}
	return nodes, adjacency
}

// routingPath returns one simple path from start to goal, inclusive.
func routingPath(adjacency map[string][]string, start, goal string) []string {
	if start == goal {
		return []string{start}
	}
	parent := map[string]string{start: ""}
	queue := []string{start}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, next := range adjacency[current] {
			if _, seen := parent[next]; seen {
				continue
			}
			parent[next] = current
			if next == goal {
				path := []string{goal}
				for node := current; node != ""; node = parent[node] {
					path = append(path, node)
				}
				for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
					path[i], path[j] = path[j], path[i]
				}
				return path
			}
			queue = append(queue, next)
		}
	}
	return nil
}

func routingNodeID(kind, name string) (string, bool) {
	switch kind {
	case "group-member", "group-provider", "group-dialer":
		return "group:" + name, true
	case "proxy-dialer":
		return "proxy:" + name, true
	case "provider-proxy", "provider-dialer":
		return "proxy-provider:" + name, true
	}
	return "", false
}

func routingTargetNodeID(ref RoutingReference, view *RoutingView) (string, bool) {
	switch ref.Namespace {
	case RoutingNamespaceTarget:
		for _, proxy := range view.Proxies {
			if proxy.Name == ref.Name {
				return "proxy:" + ref.Name, true
			}
		}
		for _, group := range view.Groups {
			if group.Name == ref.Name {
				return "group:" + ref.Name, true
			}
		}
	case RoutingNamespaceProxyProvider:
		for _, provider := range view.ProxyProviders {
			if provider.Name == ref.Name {
				return "proxy-provider:" + ref.Name, true
			}
		}
	}
	return "", false
}

func canonicalCycle(cycle []string) []string {
	if len(cycle) == 0 {
		return nil
	}
	// Remove the repeated final node, then rotate to the smallest identifier.
	nodes := append([]string(nil), cycle[:len(cycle)-1]...)
	if len(nodes) == 0 {
		return nil
	}
	min := 0
	for i := 1; i < len(nodes); i++ {
		if nodes[i] < nodes[min] {
			min = i
		}
	}
	rotated := append(append([]string(nil), nodes[min:]...), nodes[:min]...)
	return append(rotated, rotated[0])
}

func routingIssueCounts(view *RoutingView) map[string]int {
	counts := map[string]int{}
	for _, issue := range RoutingIssues(view) {
		counts[issue.Keyword] = issue.Count
	}
	return counts
}

func sortRoutingIssues(issues []RoutingIssue) {
	sort.Slice(issues, func(i, j int) bool {
		if issues[i].Code == issues[j].Code {
			return issues[i].Keyword < issues[j].Keyword
		}
		return issues[i].Code < issues[j].Code
	})
}
