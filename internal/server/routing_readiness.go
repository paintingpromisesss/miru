package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"reflect"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	"miru/internal/config"
)

// Only retained for an apply operation. Never rendered or logged: provider and
// group definitions can contain private URLs, headers and credentials.
type routingView struct {
	rules          []string
	groups         map[string]map[string]any
	providers      map[providerID]map[string]any
	listen, secret string
}

func parseRoutingView(data []byte, mode string) (routingView, error) {
	var f struct {
		Rules   []string                  `yaml:"rules"`
		NRules  []string                  `yaml:"nikki-rules"`
		Groups  []map[string]any          `yaml:"proxy-groups"`
		NGroups []map[string]any          `yaml:"nikki-proxy-groups"`
		RP      map[string]map[string]any `yaml:"rule-providers"`
		PP      map[string]map[string]any `yaml:"proxy-providers"`
		Listen  string                    `yaml:"external-controller"`
		Secret  string                    `yaml:"secret"`
	}
	if data != nil {
		var n, extra yaml.Node
		dec := yaml.NewDecoder(bytes.NewReader(data))
		if dec.Decode(&n) != nil || n.Kind != yaml.DocumentNode || len(n.Content) != 1 || n.Content[0].Kind != yaml.MappingNode || dec.Decode(&extra) != io.EOF || n.Decode(&f) != nil {
			return routingView{}, errors.New("invalid routing configuration")
		}
	}

	rules, groups := f.Rules, f.Groups
	if mode == "nikki" {
		rules, groups = f.NRules, f.NGroups
	}
	v := routingView{rules: rules, groups: map[string]map[string]any{}, providers: map[providerID]map[string]any{}, listen: f.Listen, secret: f.Secret}
	for _, g := range groups {
		n, _ := g["name"].(string)
		if n == "" || v.groups[n] != nil {
			return routingView{}, errors.New("invalid or duplicate proxy group")
		}
		v.groups[n] = g
	}
	for k, p := range f.RP {
		v.providers[providerID{"rules", k}] = p
	}
	for k, p := range f.PP {
		v.providers[providerID{"proxies", k}] = p
	}
	return v, nil
}

func containsFields(old, want, got map[string]any) bool {
	if got == nil {
		return false
	}
	for k, v := range want {
		if m, ok := v.(map[string]any); ok {
			a, _ := old[k].(map[string]any)
			b, _ := got[k].(map[string]any)
			if !containsFields(a, m, b) {
				return false
			}
			continue
		}
		g, ok := got[k]
		if !ok || !reflect.DeepEqual(g, v) {
			return false
		}
	}
	for k := range old {
		if _, kept := want[k]; !kept {
			if _, stale := got[k]; stale {
				return false
			}
		}
	}
	return true
}
func mapsMatch[K comparable](before, after, got map[K]map[string]any) bool {
	for k, def := range after {
		if !containsFields(before[k], def, got[k]) {
			return false
		}
	}
	for k := range before {
		if _, kept := after[k]; !kept {
			if _, stale := got[k]; stale {
				return false
			}
		}
	}
	return true
}
func ruleCounts(rows []string) map[string]int {
	m := make(map[string]int, len(rows))
	for _, r := range rows {
		m[r]++
	}
	return m
}

// The subscription's suffix is not owned by Miru. Preserve repeated entries
// inherited from it, but never let removing the last managed rule turn an empty
// prefix test into proof that the stale rule actually disappeared.
func generatedMatches(before, after, got routingView, prior *routingView) bool {
	if len(got.rules) < len(after.rules) || !slices.Equal(got.rules[:len(after.rules)], after.rules) {
		return false
	}
	old := ruleCounts(before.rules)
	now := ruleCounts(after.rules)
	total := ruleCounts(got.rules)
	var inherited map[string]int
	if prior != nil && len(prior.rules) >= len(before.rules) && slices.Equal(prior.rules[:len(before.rules)], before.rules) {
		inherited = ruleCounts(prior.rules[len(before.rules):])
	}
	for k, n := range old {
		if n > now[k] && total[k] > now[k]+inherited[k] {
			return false
		}
	}
	return mapsMatch(before.groups, after.groups, got.groups) && mapsMatch(before.providers, after.providers, got.providers)
}

type coreRule struct {
	Type, Payload, Proxy string
	Extra                *struct{ Disabled bool }
}

func coreKind(s string) string {
	k := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(s), "-", ""))
	if k == "IPCIDR6" {
		return "IPCIDR"
	}
	if k == "SUBRULE" {
		return "SUBRULES"
	}
	return k
}
func corePayload(k, p string) string {
	switch k {
	case "NETWORK", "GEOIP", "SRCGEOIP":
		return strings.ToLower(p)
	case "IPCIDR", "SRCIPCIDR":
		if n, e := netip.ParsePrefix(p); e == nil {
			return n.Masked().String()
		}
	case "DOMAIN", "DOMAINSUFFIX", "DOMAINKEYWORD", "DOMAINWILDCARD":
		return strings.ToLower(p)
	}
	return p
}
func unwrapPair(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 2 || s[0] != '(' || s[len(s)-1] != ')' {
		return "", false
	}
	return s[1 : len(s)-1], true
}
func splitLogicalChildren(s string) []string {
	var parts []string
	start, depth := 0, 0
	for i, ch := range s {
		switch ch {
		case '(':
			depth++
		case ')':
			depth--
			if depth < 0 {
				return nil
			}
		case ',':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	if depth != 0 {
		return nil
	}
	return append(parts, s[start:])
}

func canonicalLogicalPayload(k, p string) (string, bool) {
	inner, ok := unwrapPair(p)
	if !ok {
		return "", false
	}
	children := splitLogicalChildren(inner)
	out := make([]string, 0, len(children))
	for _, child := range children {
		sub, ok := unwrapPair(child)
		if !ok {
			return "", false
		}
		pair := config.SplitRuleFields(sub + ",_")
		if len(pair) < 2 {
			return "", false
		}
		typ := coreKind(pair[0])
		v := strings.TrimSpace(pair[1])
		if typ == "AND" || typ == "OR" || typ == "NOT" {
			v, ok = canonicalLogicalPayload(typ, v)
			if !ok {
				return "", false
			}
		} else {
			v = corePayload(typ, v)
		}
		out = append(out, "("+typ+","+v+")")
	}
	switch k {
	case "NOT":
		if len(out) == 1 {
			return "(!" + out[0] + ")", true
		}
	case "AND", "OR":
		if len(out) > 0 {
			sep := " && "
			if k == "OR" {
				sep = " || "
			}
			return "(" + strings.Join(out, sep) + ")", true
		}
	}
	return "", false
}

// Normalize only rule-type tokens in the core's printed logical expression;
// punctuation inside a payload must not be discarded. Mihomo's API omits
// no-resolve and src on some rule kinds; those exact values are checked on disk.
func normalizeLogicalCore(s string) string {
	var out strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '(' {
			out.WriteByte(s[i])
			i++
			continue
		}
		out.WriteByte('(')
		i++
		j := i
		for j < len(s) && (s[j] >= 'A' && s[j] <= 'Z' || s[j] >= 'a' && s[j] <= 'z' || s[j] >= '0' && s[j] <= '9' || s[j] == '-') {
			j++
		}
		if j > i && j < len(s) && s[j] == ',' {
			k := coreKind(s[i:j])
			out.WriteString(k)
			out.WriteByte(',')
			i = j + 1
			if k == "NETWORK" || k == "GEOIP" || k == "SRCGEOIP" {
				j = i
				for j < len(s) && s[j] != ')' {
					j++
				}
				out.WriteString(corePayload(k, s[i:j]))
				i = j
			}
		}
	}
	return out.String()
}
func matchesRule(raw string, actual coreRule) bool {
	parts := config.SplitRuleFields(raw)
	if len(parts) < 2 || actual.Extra != nil && actual.Extra.Disabled {
		return false
	}
	k := coreKind(parts[0])
	if k == "IPCIDR" && len(parts) > 3 {
		for _, opt := range parts[3:] {
			if strings.EqualFold(strings.TrimSpace(opt), "src") {
				k = "SRCIPCIDR"
			}
		}
	}
	if k != coreKind(actual.Type) {
		return false
	}
	if k == "MATCH" {
		return len(parts) == 2 && strings.TrimSpace(parts[1]) == actual.Proxy && actual.Payload == ""
	}
	if len(parts) < 3 || strings.TrimSpace(parts[2]) != actual.Proxy {
		return false
	}
	p := strings.TrimSpace(parts[1])
	if k == "AND" || k == "OR" || k == "NOT" {
		want, ok := canonicalLogicalPayload(k, p)
		return ok && want == normalizeLogicalCore(actual.Payload)
	}
	return corePayload(k, p) == corePayload(k, actual.Payload)
}

func (s *Server) getControllerJSON(ctx context.Context, path string, out any) bool {
	c := s.operationConnection(ctx)
	if c.origin == "" {
		return false
	}
	req, e := c.request(ctx, http.MethodGet, path, nil)
	if e != nil {
		return false
	}
	resp, e := s.controllerDo(req)
	if e != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return false
	}
	const max = 4 << 20
	b, e := io.ReadAll(io.LimitReader(resp.Body, max+1))
	return e == nil && len(b) <= max && json.Unmarshal(b, out) == nil
}

type coreGroup struct {
	Type                          string
	All                           []string
	TestURL, ExpectedStatus, Icon string
	Hidden                        bool
}

func matchesGroup(w map[string]any, g coreGroup) bool {
	typ, _ := w["type"].(string)
	if typ == "select" {
		typ = "selector"
	}
	if coreKind(typ) != coreKind(g.Type) || g.All == nil {
		return false
	}
	for field, val := range map[string]string{"url": g.TestURL, "expected-status": g.ExpectedStatus, "icon": g.Icon} {
		if x, present := w[field]; present && fmt.Sprint(x) != val {
			return false
		}
	}
	if h, present := w["hidden"]; present && h != g.Hidden {
		return false
	}
	var fixed []string
	if values, ok := w["proxies"].([]any); ok {
		for _, v := range values {
			n, ok := v.(string)
			if !ok {
				return false
			}
			fixed = append(fixed, n)
		}
	}
	dynamic := w["use"] != nil || w["include-all"] == true || w["include-all-proxies"] == true || w["include-all-providers"] == true
	if !dynamic && w["filter"] == nil && w["exclude-filter"] == nil && len(fixed) > 0 {
		return slices.Equal(fixed, g.All)
	}
	if w["filter"] != nil || w["exclude-filter"] != nil {
		return true
	} // exact filters verified in the generated file
	i := 0
	for _, p := range g.All {
		if i < len(fixed) && p == fixed[i] {
			i++
		}
	}
	return i == len(fixed)
}

func (s *Server) activeMatches(ctx context.Context, before, after, active routingView, manual bool) bool {
	if manual || !slices.Equal(before.rules, after.rules) {
		var body struct{ Rules []coreRule }
		if !s.getControllerJSON(ctx, "/rules", &body) || body.Rules == nil || len(body.Rules) != len(active.rules) {
			return false
		}
		for i, r := range active.rules {
			if !matchesRule(r, body.Rules[i]) {
				return false
			}
		}
	}
	if (manual && len(after.groups) > 0) || !reflect.DeepEqual(before.groups, after.groups) {
		var body struct{ Proxies map[string]json.RawMessage }
		if !s.getControllerJSON(ctx, "/proxies", &body) || body.Proxies == nil {
			return false
		}
		for k, def := range after.groups {
			if !manual && reflect.DeepEqual(before.groups[k], def) {
				continue
			}
			var g coreGroup
			if json.Unmarshal(body.Proxies[k], &g) != nil || !matchesGroup(def, g) {
				return false
			}
		}
		for k := range before.groups {
			if _, ok := after.groups[k]; !ok {
				if _, ok := body.Proxies[k]; ok {
					return false
				}
			}
		}
	}
	return true
}

const savedHeader = "X-Miru-Saved"
const coreHeader = "X-Miru-Core"
const providersHeader = "X-Miru-Providers"

func setApplyEvidence(h http.Header, providers int) {
	h.Set(savedHeader, "yes")
	h.Set(coreHeader, "confirmed")
	if providers > 0 {
		h.Set(providersHeader, "ready")
	} else {
		h.Set(providersHeader, "not-needed")
	}
}

type applyStageError struct {
	stage string
	err   error
}

func (e *applyStageError) Error() string { return e.err.Error() }
func (e *applyStageError) Unwrap() error { return e.err }
func setApplyFailure(h http.Header, e error) {
	h.Set(savedHeader, "yes")
	var stage *applyStageError
	if errors.As(e, &stage) && stage.stage == "providers" {
		h.Set(coreHeader, "confirmed")
		h.Set(providersHeader, "unconfirmed")
	} else {
		h.Set(coreHeader, "unconfirmed")
		h.Set(providersHeader, "not-checked")
	}
}
