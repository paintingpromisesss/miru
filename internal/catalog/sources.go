package catalog

import "time"

// NewSources constructs one cache per repository/ref. A custom default does
// not replace the two built-in choices. Token-bearing requests are sent only
// to the GitHub API by fetchTree, never to the public raw Tachyon manifest.
func NewSources(repo, ref, token string, ttl time.Duration, proxy string) (*Catalog, map[string]*Catalog) {
	named := map[string]*Catalog{
		"tachyon":   NewCatalog("paintingpromisesss/tachyon-mihomo", "generated", token, ttl, proxy),
		"metacubex": NewCatalog("MetaCubeX/meta-rules-dat", "meta", token, ttl, proxy),
	}
	for _, c := range named {
		if c.repo == repo && c.ref == ref {
			return c, named
		}
	}
	return NewCatalog(repo, ref, token, ttl, proxy), named
}
