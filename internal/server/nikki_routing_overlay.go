package server

import (
	"errors"
	"fmt"
	"strings"

	"miru/internal/config"
)

// The overlay rejects affected edits when the generated runtime cannot be
// proven to contain the current source. Callers should treat every sentinel as
// "dependency data unavailable", never as "no dependencies".
var (
	ErrNikkiRuntimeUnavailable = errors.New("effective Nikki routing view is unavailable")
	ErrNikkiRuntimeStale       = errors.New("effective Nikki routing view is stale")
	ErrNikkiRuntimeAmbiguous   = errors.New("effective Nikki routing view is ambiguous")
)

// OverlayNikkiRouting returns the effective routing view for a candidate,
// replacing only copies proven to come from the before source. It never writes
// the runtime file. The candidate view is not mutated.
func OverlayNikkiRouting(before, candidate, runtime *config.RoutingView) (*config.RoutingView, error) {
	if before == nil {
		before = &config.RoutingView{}
	}
	if candidate == nil {
		candidate = &config.RoutingView{}
	}
	if runtime == nil || runtimeEmpty(runtime) {
		return nil, fmt.Errorf("%w: no routing snapshot", ErrNikkiRuntimeUnavailable)
	}

	if err := verifyRulePrefix(before, runtime); err != nil {
		return nil, err
	}
	if err := verifyNamed("group", before.Groups, runtime.Groups,
		func(g config.RoutingGroup) string { return g.Name },
		func(a, b config.RoutingGroup) bool { return a.RoutingEquivalent(b) }); err != nil {
		return nil, err
	}
	if err := verifyNamed("proxy", before.Proxies, runtime.Proxies,
		func(p config.RoutingProxy) string { return p.Name },
		func(a, b config.RoutingProxy) bool { return a.RoutingEquivalent(b) }); err != nil {
		return nil, err
	}
	if err := verifyNamed("proxy-provider", before.ProxyProviders, runtime.ProxyProviders,
		func(p config.RoutingProxyProvider) string { return p.Name },
		func(a, b config.RoutingProxyProvider) bool { return a.RoutingEquivalent(b) }); err != nil {
		return nil, err
	}
	if err := verifyNamed("rule-provider", before.RuleProviders, runtime.RuleProviders,
		func(p config.RoutingRuleProvider) string { return p.Name },
		func(a, b config.RoutingRuleProvider) bool { return a.RoutingEquivalent(b) }); err != nil {
		return nil, err
	}
	if err := verifyNamed("sub-rule", before.SubRules, runtime.SubRules,
		func(s config.RoutingSubRule) string { return s.Name },
		func(a, b config.RoutingSubRule) bool { return a.RoutingEquivalent(b) }); err != nil {
		return nil, err
	}

	merged := &config.RoutingView{
		Origin:         "effective:" + candidate.Origin,
		Proxies:        overlayNamed(runtime.Proxies, before.Proxies, candidate.Proxies, func(p config.RoutingProxy) string { return p.Name }),
		Groups:         overlayNamed(runtime.Groups, before.Groups, candidate.Groups, func(g config.RoutingGroup) string { return g.Name }),
		ProxyProviders: overlayNamed(runtime.ProxyProviders, before.ProxyProviders, candidate.ProxyProviders, func(p config.RoutingProxyProvider) string { return p.Name }),
		RuleProviders:  overlayNamed(runtime.RuleProviders, before.RuleProviders, candidate.RuleProviders, func(p config.RoutingRuleProvider) string { return p.Name }),
		SubRules:       overlayNamed(runtime.SubRules, before.SubRules, candidate.SubRules, func(s config.RoutingSubRule) string { return s.Name }),
		Rules:          appendCandidateRules(candidate.Rules, runtime.Rules, len(before.Rules)),
		Opaque:         append(append([]string(nil), candidate.Opaque...), runtime.Opaque...),
	}
	return merged.Rebuild(), nil
}

// ValidateNikkiRoutingChange overlays both sides and checks only edges
// introduced by the candidate.
func ValidateNikkiRoutingChange(before, candidate, runtime *config.RoutingView) error {
	beforeEffective, err := OverlayNikkiRouting(before, before, runtime)
	if err != nil {
		return err
	}
	candidateEffective, err := OverlayNikkiRouting(before, candidate, runtime)
	if err != nil {
		return err
	}
	return config.ValidateRoutingChange(beforeEffective, candidateEffective)
}

// LoadEffectiveRouting reads the generated runtime once, without writing it.
func LoadEffectiveRouting(path string) (*config.RoutingView, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("%w: effective path is not configured", ErrNikkiRuntimeUnavailable)
	}
	editor, err := config.NewYAMLEditor(path)
	if err != nil {
		return nil, fmt.Errorf("%w: cannot read effective configuration", ErrNikkiRuntimeUnavailable)
	}
	view, err := editor.RoutingView()
	if err != nil {
		return nil, fmt.Errorf("%w: cannot inspect effective configuration", ErrNikkiRuntimeUnavailable)
	}
	return view, nil
}

func runtimeEmpty(view *config.RoutingView) bool {
	return len(view.Rules) == 0 &&
		len(view.Groups) == 0 &&
		len(view.Proxies) == 0 &&
		len(view.ProxyProviders) == 0 &&
		len(view.RuleProviders) == 0 &&
		len(view.SubRules) == 0
}

func verifyRulePrefix(before, runtime *config.RoutingView) error {
	if len(runtime.Rules) < len(before.Rules) {
		return fmt.Errorf("%w: editable rule prefix is shorter than the source", ErrNikkiRuntimeStale)
	}
	for i := range before.Rules {
		if runtime.Rules[i].Text != before.Rules[i].Text {
			return fmt.Errorf("%w: editable rule prefix differs at source rule %d", ErrNikkiRuntimeStale, i)
		}
	}
	return nil
}

func verifyNamed[T any](kind string, before, runtime []T, name func(T) string, equivalent func(T, T) bool) error {
	for _, source := range before {
		sourceName := name(source)
		var match *T
		count := 0
		for i := range runtime {
			if name(runtime[i]) != sourceName {
				continue
			}
			count++
			match = &runtime[i]
		}
		if count == 0 {
			return fmt.Errorf("%w: managed %s %q is missing", ErrNikkiRuntimeStale, kind, sourceName)
		}
		if count > 1 {
			return fmt.Errorf("%w: multiple %s definitions named %q", ErrNikkiRuntimeAmbiguous, kind, sourceName)
		}
		if !equivalent(source, *match) {
			return fmt.Errorf("%w: managed %s %q differs from source", ErrNikkiRuntimeAmbiguous, kind, sourceName)
		}
	}
	return nil
}

func overlayNamed[T any](runtime, before, candidate []T, name func(T) string) []T {
	managed := make(map[string]bool, len(before))
	for _, item := range before {
		managed[name(item)] = true
	}
	merged := make([]T, 0, len(runtime)+len(candidate))
	for _, item := range runtime {
		if !managed[name(item)] {
			merged = append(merged, item)
		}
	}
	return append(merged, candidate...)
}

func appendCandidateRules(candidate, runtime []config.RoutingRule, beforeCount int) []config.RoutingRule {
	merged := make([]config.RoutingRule, 0, len(candidate)+len(runtime)-beforeCount)
	merged = append(merged, candidate...)
	if beforeCount < len(runtime) {
		merged = append(merged, runtime[beforeCount:]...)
	}
	return merged
}
