package server

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"

	"miru/internal/config"
)

// A provider cache is identified by its exact source, never its display name.
// Keep the full URL internal: query/path tokens can distinguish different lists.
type ruleSource struct{ url, behavior, format string }

func sourceOf(p config.RuleProviderEntry) ruleSource {
	return ruleSource{p.URL, p.Behavior, p.Format}
}
func (id ruleSource) complete() bool { return id.url != "" && id.behavior != "" && id.format != "" }

var errCacheClaimed = errors.New("rule cache path already exists or is reserved; choose an unused path")

func declaredCachePaths(ed *config.YAMLEditor) []string {
	var paths []string
	for _, p := range ed.GetRuleProviders() {
		if p.Path != "" {
			paths = append(paths, p.Path)
		}
	}
	for _, p := range ed.GetProxyProviders() {
		if p.Path != "" {
			paths = append(paths, p.Path)
		}
	}
	return paths
}

// Reject occupied paths (including dangling symlinks) and yet-to-be-created
// paths already claimed by either the editable source or Nikki's effective
// config. Compare parent inodes to handle two spellings through an in-root link.
func (s *Server) cachePathFree(path string) error {
	key, err := s.ruleCacheKey(path)
	if err != nil {
		return err
	}
	root, err := s.openRuleCache()
	if err != nil {
		return errRuleCachePath
	}
	defer root.Close()
	if _, err = root.Lstat(key); err == nil {
		return errCacheClaimed
	} else if !errors.Is(err, os.ErrNotExist) {
		return errRuleCachePath
	}
	parent, err := root.Stat(filepath.Dir(key))
	if err != nil || !parent.IsDir() {
		return errRuleCachePath
	}
	if snap := s.published.Load(); snap != nil {
		for _, list := range [][]string{snap.cachePaths, snap.effectiveCachePaths} {
			for _, p := range list {
				other, err := s.ruleCacheKey(p)
				if err != nil || filepath.Base(other) != filepath.Base(key) {
					continue
				}
				if other == key {
					return errCacheClaimed
				}
				if d, err := root.Stat(filepath.Dir(other)); err == nil && os.SameFile(d, parent) {
					return errCacheClaimed
				}
			}
		}
	}
	return nil
}

func ruleExtension(format string) string {
	switch format {
	case "mrs":
		return ".mrs"
	case "text":
		return ".txt"
	case "yaml":
		return ".yaml"
	}
	return ""
}

func (s *Server) freshCachePath(format string) (string, error) {
	ext := ruleExtension(format)
	if ext == "" {
		return "", errors.New("unsupported rule format")
	}
	// Opaque rather than a source hash: neither a URL nor a guessable credential
	// fingerprint appears in a filename. Do not materialize candidate bytes here.
	for range 4 {
		p, err := s.defaultRuleCachePath("miru-" + rand.Text() + ext)
		if err != nil {
			return "", err
		}
		if err = s.cachePathFree(p); err == nil {
			return p, nil
		} else if !errors.Is(err, errCacheClaimed) {
			return "", err
		}
	}
	return "", errCacheClaimed
}

type cacheFile struct {
	exists bool
	size   int64
}

// The configured path is authoritative. os.Root rejects symlinks resolving
// outside the cache directory; only regular files provide a positive answer.
func (s *Server) cacheFileAt(root *os.Root, path string) cacheFile {
	if root == nil || path == "" {
		return cacheFile{}
	}
	key, err := s.ruleCacheKey(path)
	if err != nil {
		return cacheFile{}
	}
	info, err := root.Stat(key)
	if err != nil || !info.Mode().IsRegular() {
		return cacheFile{}
	}
	return cacheFile{true, info.Size()}
}
