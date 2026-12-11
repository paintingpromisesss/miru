package server

import (
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"slices"
	"strings"

	"miru/internal/config"
)

// A generation owns all its slices/maps and is never mutated after Store.
// Unlike an editor it retains no YAML tree. Private provider URLs are projected
// away by the same API projection used before snapshots existed.
type configSnapshot struct {
	cachePaths, effectiveCachePaths                                          []string
	source, effective                                                        os.FileInfo
	mode, effectivePath                                                      string
	sourceSecret, effectiveSecret, effectiveOrigin                           string
	sourceDigest                                                             [sha256.Size]byte
	rules, groups, sourceTargets, effectiveTargets, targets, active, blocked []string
	activeSet, quic                                                          map[string]bool
	global, rulesPositional                                                  bool
	providers                                                                []config.RuleProviderEntry
	groupEntries                                                             []config.ProxyGroupEntry
	proxyProviders                                                           []ProxyProviderResponse
}

func sameGeneration(a, b os.FileInfo) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime() == b.ModTime() && a.Mode() == b.Mode() && sameChangeTime(a, b)
}

func optionalStat(path string) (os.FileInfo, error) {
	if path == "" {
		return nil, nil
	}
	fi, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return fi, err
}

// Bind the bytes to the inspected generation, including atomic replaces or a
// concurrent in-place edit. An unstable read is not installed; the next request
// can retry. An updater should use atomic rename for whole-file replacement.
func readGeneration(path, mode string, expected os.FileInfo) (*config.YAMLEditor, [sha256.Size]byte, error) {
	if expected == nil || !expected.Mode().IsRegular() {
		return nil, [sha256.Size]byte{}, errors.New("configuration is not a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, [sha256.Size]byte{}, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return nil, [sha256.Size]byte{}, err
	}
	if !opened.Mode().IsRegular() || !sameGeneration(expected, opened) {
		return nil, [sha256.Size]byte{}, errors.New("configuration changed while opening")
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, [sha256.Size]byte{}, err
	}
	after, err := os.Stat(path)
	if err != nil {
		return nil, [sha256.Size]byte{}, err
	}
	if !sameGeneration(opened, after) {
		return nil, [sha256.Size]byte{}, errors.New("configuration changed while reading")
	}
	ed, err := config.ParseModeEditor(path, mode, data)
	if err != nil {
		return nil, [sha256.Size]byte{}, err
	}
	return ed, sha256.Sum256(data), nil
}

// Called with snapshotMu held, or by New before the server is exposed. Source and
// runtime have independent stamps: an unchanged large Nikki file is not read
// again merely because the editable mixin changed.
func (s *Server) refreshSnapshotLocked() (*configSnapshot, error) {
	previous := s.published.Load()
	if s.editor == nil {
		if previous != nil {
			return previous, nil
		}
		snap := &configSnapshot{}
		s.published.Store(snap)
		return snap, nil
	}
	stamp, err := os.Stat(s.configPath)
	if err != nil {
		return nil, err
	}
	runtimePath := ""
	if s.mode == "nikki" {
		runtimePath = s.effectivePath
	}
	runtime, err := optionalStat(runtimePath)
	if err != nil {
		return nil, err
	}
	sourceChanged := previous == nil || s.mode != previous.mode || !sameGeneration(previous.source, stamp)
	runtimeChanged := previous == nil || runtimePath != previous.effectivePath || !sameGeneration(previous.effective, runtime)
	if !sourceChanged && !runtimeChanged {
		return previous, nil
	}
	var snap configSnapshot
	if previous != nil {
		snap = *previous
	}
	if sourceChanged {
		ed, rev, err := readGeneration(s.configPath, s.mode, stamp)
		if err != nil {
			return nil, err
		}
		snap.sourceDigest, snap.source, snap.mode = rev, stamp, s.mode
		snap.sourceSecret = ed.GetSecret()
		snap.cachePaths = declaredCachePaths(ed)
		snap.rules, snap.rulesPositional = ed.RulesForPositions()
		snap.groups, snap.sourceTargets = ed.GetProxyGroups(), ed.GetDiscoveredProxies()
		snap.providers, snap.groupEntries, snap.proxyProviders = ed.GetRuleProviders(), ed.GetProxyGroupEntries(), projectProxyProviders(ed.GetProxyProviders())
		snap.active = ed.GetRuleSetNames()
		snap.quic, snap.global = ed.AutomaticQuicSettings()
		snap.activeSet = make(map[string]bool, len(snap.active))
		for _, name := range snap.active {
			snap.activeSet[name] = true
		}
		snap.blocked = make([]string, 0)
		seen := map[string]bool{}
		addBlock := func(name string) {
			key := strings.ToLower(name)
			if snap.quic[name] && !seen[key] {
				snap.blocked = append(snap.blocked, name)
				seen[key] = true
			}
		}
		for _, p := range snap.providers {
			addBlock(p.Name)
		}
		for _, name := range snap.active {
			addBlock(name)
		}
	}
	if runtimeChanged {
		snap.effective, snap.effectivePath = runtime, runtimePath
		snap.effectiveSecret, snap.effectiveOrigin = "", ""
		snap.effectiveTargets = nil
		snap.effectiveCachePaths = nil
		if runtime != nil {
			ed, _, err := readGeneration(runtimePath, "standalone", runtime)
			if err != nil {
				return nil, err
			}
			snap.effectiveTargets, snap.effectiveSecret = ed.GetDiscoveredProxies(), ed.GetSecret()
			snap.effectiveCachePaths = declaredCachePaths(ed)
			snap.effectiveOrigin = localControllerOrigin(ed.ControllerListen())
		}
	}
	snap.targets = slices.Clone(snap.sourceTargets)
	for _, v := range snap.effectiveTargets {
		if !slices.Contains(snap.targets, v) {
			snap.targets = append(snap.targets, v)
		}
	}
	snap.targets = slices.DeleteFunc(snap.targets, func(v string) bool { return strings.ContainsAny(v, ",\r\n") })
	s.published.Store(&snap)
	return &snap, nil
}

func (s *Server) readSnapshot() (*configSnapshot, error) {
	// Serialize only metadata inspection and publication, not apply, remote
	// work or output. A reader racing another reader's external refresh waits
	// for its coherent result. During a mutation, never inspect staged bytes.
	s.snapshotMu.Lock()
	defer s.snapshotMu.Unlock()
	if s.editing {
		if current := s.published.Load(); current != nil {
			return current, nil
		}
	}
	return s.refreshSnapshotLocked()
}
