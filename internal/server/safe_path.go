package server

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"miru/internal/config"
)

const maxPreviewBytes = 8 << 20

var errRuleCachePath = errors.New("invalid rule cache path")
var errProxyProviderPath = errors.New("invalid proxy-provider path")

func validRuleName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\,\x00\r\n")
}

func (s *Server) ruleHome() string {
	if s.mode == "nikki" {
		if s.effectivePath != "" {
			return filepath.Dir(s.effectivePath)
		}
		return "/etc/nikki/run"
	}
	if s.configPath != "" {
		return filepath.Dir(s.configPath)
	}
	return "/etc/mihomo"
}

func (s *Server) ruleCacheKey(path string) (string, error) {
	if path == "" || s.rulesDir == "" || strings.ContainsAny(path, "\\\x00\r\n") {
		return "", errRuleCachePath
	}
	for part := range strings.SplitSeq(path, string(filepath.Separator)) {
		if part == ".." {
			return "", errRuleCachePath
		}
	}
	root, err := filepath.Abs(s.rulesDir)
	if err != nil {
		return "", errRuleCachePath
	}
	if !filepath.IsAbs(path) {
		path, err = filepath.Abs(filepath.Join(s.ruleHome(), path))
		if err != nil {
			return "", errRuleCachePath
		}
	}
	key, err := filepath.Rel(root, path)
	if err != nil || key == "." || !filepath.IsLocal(key) {
		return "", errRuleCachePath
	}
	return key, nil
}

func (s *Server) defaultRuleCachePath(filename string) (string, error) {
	base := "rules"
	if s.mode == "nikki" {
		base = "ruleset"
	}
	legacy := filepath.Join(base, filename)
	if key, err := s.ruleCacheKey(legacy); err == nil && key == filename {
		return "./" + legacy, nil
	}
	if s.rulesDir == "" {
		return "", errRuleCachePath
	}
	return filepath.Abs(filepath.Join(s.rulesDir, filename))
}

// proxyProviderRoot is the core-relative directory where Mihomo/Nikki keep
// proxy-provider caches. Miru validates paths here but never reads or deletes
// the cache itself.
func (s *Server) proxyProviderRoot() string {
	return filepath.Join(s.ruleHome(), "proxy_providers")
}

func (s *Server) proxyProviderPathKey(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", nil
	}
	if strings.ContainsAny(path, "\\\x00\r\n") {
		return "", errProxyProviderPath
	}
	for part := range strings.SplitSeq(path, string(filepath.Separator)) {
		if part == ".." {
			return "", errProxyProviderPath
		}
	}
	root, err := filepath.Abs(s.proxyProviderRoot())
	if err != nil {
		return "", errProxyProviderPath
	}
	if !filepath.IsAbs(path) {
		path, err = filepath.Abs(filepath.Join(s.ruleHome(), path))
		if err != nil {
			return "", errProxyProviderPath
		}
	}
	key, err := filepath.Rel(root, filepath.Clean(path))
	if err != nil || key == "." || !filepath.IsLocal(key) {
		return "", errProxyProviderPath
	}
	return key, nil
}

func (s *Server) validateProxyProviderPath(path string) error {
	_, err := s.proxyProviderPathKey(path)
	return err
}

func (s *Server) openRuleCache() (*os.Root, error) {
	if s.rulesDir == "" {
		return nil, errRuleCachePath
	}
	return os.OpenRoot(s.rulesDir)
}

func (s *Server) validateRuleCachePath(path string) error {
	key, err := s.ruleCacheKey(path)
	if err != nil {
		return err
	}
	root, err := s.openRuleCache()
	if err != nil {
		return errRuleCachePath
	}
	defer root.Close()
	if info, err := root.Stat(key); err == nil && info.Mode().IsRegular() {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return errRuleCachePath
	}
	if _, err := root.Lstat(key); !errors.Is(err, os.ErrNotExist) {
		return errRuleCachePath
	}
	if parent, err := root.Stat(filepath.Dir(key)); err != nil || !parent.IsDir() {
		return errRuleCachePath
	}
	return nil
}

func (s *Server) readConfiguredRuleCache(path string) ([]byte, error) {
	key, err := s.ruleCacheKey(path)
	if err != nil {
		return nil, err
	}
	return s.readRuleCache(key)
}

// Open through the configured root, not through a client path. Capturing the
// size and identity from the opened descriptor supports immutable rename-style
// updates and does not trust a pathname stat across the open.
func (s *Server) openRegularRuleCache(key string) (*os.File, os.FileInfo, error) {
	if s.rulesDir == "" || key == "." || !filepath.IsLocal(key) {
		return nil, nil, errRuleCachePath
	}
	root, err := s.openRuleCache()
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	info, err := root.Stat(key)
	if err != nil || !info.Mode().IsRegular() {
		return nil, nil, errRuleCachePath
	}
	f, err := root.OpenFile(key, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	info, err = f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, nil, errRuleCachePath
	}
	return f, info, nil
}

func (s *Server) readRuleCache(key string) ([]byte, error) {
	f, info, err := s.openRegularRuleCache(key)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if info.Size() > maxPreviewBytes {
		return nil, errRuleCachePath
	}
	b, err := io.ReadAll(io.LimitReader(f, maxPreviewBytes+1))
	if len(b) > maxPreviewBytes {
		return nil, errors.New("ruleset exceeds preview limit")
	}
	return b, err
}

// unsharedRuleCacheKey returns the root-relative cache key for an HTTP
// provider only when no remaining provider reads the same cache file.
func (s *Server) unsharedRuleCacheKey(removed config.RuleProviderEntry, remaining []config.RuleProviderEntry) (string, error) {
	if removed.Type != "http" {
		return "", nil
	}
	key, err := s.ruleCacheKey(removed.Path)
	if err != nil {
		return "", nil
	}
	root, err := s.openRuleCache()
	if err != nil {
		return "", err
	}
	defer root.Close()
	info, err := root.Lstat(key)
	if errors.Is(err, os.ErrNotExist) || (err == nil && !info.Mode().IsRegular()) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	for _, ref := range remaining {
		if ref.Path == "" {
			return "", nil
		}
		other, err := s.ruleCacheKey(ref.Path)
		if err != nil || other == key {
			return "", nil
		}
		otherInfo, err := root.Stat(other)
		if (err == nil && os.SameFile(info, otherInfo)) || (err != nil && !errors.Is(err, os.ErrNotExist)) {
			return "", nil
		}
	}
	return key, nil
}

func (s *Server) removeRuleCacheKey(key string) error {
	if key == "." || !filepath.IsLocal(key) {
		return errRuleCachePath
	}
	root, err := s.openRuleCache()
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := root.Lstat(key)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errRuleCachePath
	}
	return root.Remove(key)
}
