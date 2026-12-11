package server

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"miru/internal/catalog"
	"miru/internal/config"
)

type CatalogItemResponse struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	AppliedName  string `json:"applied_name,omitempty"`
	Path         string `json:"path"`
	Category     string `json:"category"`
	Behavior     string `json:"behavior"`
	Format       string `json:"format,omitempty"`
	RuleCount    int    `json:"rule_count,omitempty"`
	Size         int    `json:"size"`
	URL          string `json:"url"`
	Applied      bool   `json:"applied"`
	Registered   bool   `json:"registered"`
	ProviderName string `json:"provider_name,omitempty"`
	BlockQUIC    bool   `json:"block_quic"`
	Downloaded   bool   `json:"downloaded"`
	HasDiff      bool   `json:"has_diff"` // true only for a proven difference; false does not imply equality
	Comparison   string `json:"comparison"`
	DiskSize     int64  `json:"disk_size,omitempty"`
}

// catalogDisplayURL keeps the public source path while dropping any userinfo,
// query, or fragment that a catalog feed could carry.
func catalogDisplayURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	u.User = nil
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	u.RawFragment = ""
	return u.String()
}

func catalogItemID(catalogID string, generation uint64, f catalog.GitHubFile) string {
	h := sha256.New()
	for _, v := range []string{catalogID, f.Name, f.Path, f.Category, f.URL, f.Behavior, f.Format} {
		fmt.Fprintf(h, "%d:%s", len(v), v)
	}
	return fmt.Sprintf("g%d.%x", generation, h.Sum(nil))
}

func splitCatalogItemID(id string) (uint64, bool) {
	gen, hash, ok := strings.Cut(id, ".")
	if !ok || !strings.HasPrefix(gen, "g") || hash == "" {
		return 0, false
	}
	n, err := strconv.ParseUint(gen[1:], 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

func (s *Server) catalogByID(id string) (*catalog.Catalog, string, bool) {
	if id == "" || id == "default" {
		if s.catalog == nil {
			return nil, "", false
		}
		for _, name := range []string{"metacubex", "tachyon"} {
			if s.catalog == s.catalogs[name] {
				return s.catalog, name, true
			}
		}
		return s.catalog, "default", true
	}
	c, ok := s.catalogs[id]
	return c, id, ok
}

func (s *Server) resolveCatalogItem(catalogID, itemID string) (catalog.GitHubFile, int, string) {
	cat, id, ok := s.catalogByID(catalogID)
	if !ok {
		return catalog.GitHubFile{}, http.StatusNotFound, "Unknown catalog selection"
	}
	generation, ok := splitCatalogItemID(itemID)
	if !ok {
		return catalog.GitHubFile{}, http.StatusNotFound, "Unknown catalog item"
	}
	snapshot := cat.Snapshot()
	if generation != snapshot.Generation {
		return catalog.GitHubFile{}, http.StatusConflict, "Catalog selection is stale; reload the catalog"
	}
	for _, f := range snapshot.Files {
		if catalogItemID(id, snapshot.Generation, f) == itemID {
			return f, 0, ""
		}
	}
	return catalog.GitHubFile{}, http.StatusNotFound, "Unknown catalog item"
}

func (s *Server) handleCatalog(w http.ResponseWriter, r *http.Request) {
	refresh := r.URL.Path == "/api/catalog/refresh"
	if refresh && r.Method != http.MethodPost || !refresh && r.Method != http.MethodGet && r.Method != http.MethodHead {
		if refresh {
			w.Header().Set("Allow", "POST")
		} else {
			w.Header().Set("Allow", "GET, HEAD")
		}
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	query := r.URL.Query()
	if !refresh && (query.Has("action") || query.Has("refresh")) {
		writeError(w, http.StatusBadRequest, "Use POST /api/catalog/refresh to refresh the catalog")
		return
	}
	selected, catalogID, ok := s.catalogByID(query.Get("source"))
	if !ok {
		if source := query.Get("source"); source != "" && source != "default" {
			writeError(w, http.StatusBadRequest, "Unknown catalog")
		} else {
			writeError(w, http.StatusServiceUnavailable, "Catalog unavailable")
		}
		return
	}

	// A shared failure cooldown applies across aliases. Neither GET nor HEAD
	// initiates or waits for a fetch; only the protected POST may refresh.
	if refresh {
		_ = selected.Refresh(r.Context())
		if r.Context().Err() != nil {
			return
		}
	}
	var snapshot catalog.Snapshot
	if r.Method == http.MethodHead {
		if _, err := s.readSnapshot(); err != nil {
			writeError(w, http.StatusInternalServerError, "Could not read catalog routing status")
			return
		}
		snapshot = selected.Metadata()
	} else {
		snapshot = selected.Snapshot()
	}
	const refreshWarning = "Catalog refresh failed"
	retrySeconds := int64((snapshot.RetryAfter + time.Second - 1) / time.Second)
	if retrySeconds > 0 {
		w.Header().Set("Retry-After", strconv.FormatInt(retrySeconds, 10))
	}
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if snapshot.Failed && snapshot.LoadedAt.IsZero() {
			w.WriteHeader(http.StatusBadGateway)
		} else {
			w.WriteHeader(http.StatusOK)
		}
		return
	}
	if snapshot.Failed && snapshot.LoadedAt.IsZero() {
		message := refreshWarning
		if retrySeconds > 0 {
			message += fmt.Sprintf("; retry in %d s", retrySeconds)
		}
		writeError(w, http.StatusBadGateway, message)
		return
	}
	if r.Context().Err() != nil {
		return
	}

	providers, activeSet, quicSet, err := s.catalogConfigStatus()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Could not read catalog routing status")
		return
	}

	// Index actual source tuples once. Catalog reads never walk the cache or
	// fetch content. If several providers use one source, prefer a saved route.
	bySource := make(map[ruleSource]*config.RuleProviderEntry, len(providers))
	for i := range providers {
		p := &providers[i]
		key := sourceOf(*p)
		if p.Type != "http" || !key.complete() {
			continue
		}
		old := bySource[key]
		if old == nil || activeSet[p.Name] && !activeSet[old.Name] {
			bySource[key] = p
		}
	}
	root, _ := s.openRuleCache()
	if root != nil {
		defer root.Close()
	}
	facts := make(map[string]cacheFile)
	items := make([]CatalogItemResponse, len(snapshot.Files))
	for i, f := range snapshot.Files {
		matchedProv := bySource[ruleSource{f.URL, f.Behavior, f.Format}]
		providerName, appliedName := "", ""
		isApplied := false
		if matchedProv != nil {
			providerName = matchedProv.Name
			isApplied = activeSet[providerName]
			if isApplied {
				appliedName = providerName
			}
		}

		var file cacheFile
		if matchedProv != nil && matchedProv.Path != "" {
			var ok bool
			file, ok = facts[matchedProv.Path]
			if !ok {
				file = s.cacheFileAt(root, matchedProv.Path)
				facts[matchedProv.Path] = file
			}
		}
		comparison := "unknown"
		if file.exists && f.Size > 0 && int64(f.Size) != file.size {
			comparison = "different"
		}

		items[i] = CatalogItemResponse{
			ID:           catalogItemID(catalogID, snapshot.Generation, f),
			Name:         f.Name,
			AppliedName:  appliedName,
			Path:         f.Path,
			Category:     f.Category,
			Behavior:     f.Behavior,
			Format:       f.Format,
			RuleCount:    f.RuleCount,
			Size:         f.Size,
			URL:          catalogDisplayURL(f.URL),
			Applied:      isApplied,
			Registered:   matchedProv != nil,
			ProviderName: providerName,
			BlockQUIC:    isApplied && quicSet[appliedName],
			Downloaded:   file.exists,
			HasDiff:      comparison == "different",
			Comparison:   comparison,
			DiskSize:     file.size,
		}
	}

	var loadedAt, warning string
	if !snapshot.LoadedAt.IsZero() {
		loadedAt = snapshot.LoadedAt.UTC().Format(time.RFC3339)
	}
	if snapshot.Failed {
		warning = refreshWarning
	}

	resp := map[string]interface{}{
		"items":               items,
		"count":               len(items),
		"catalog_id":          catalogID,
		"loaded_at":           loadedAt,
		"stale":               snapshot.Stale,
		"warning":             warning,
		"retry_after_seconds": retrySeconds,
	}

	if r.Context().Err() != nil {
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) catalogConfigStatus() ([]config.RuleProviderEntry, map[string]bool, map[string]bool, error) {
	snap, err := s.readSnapshot()
	if err != nil {
		return nil, nil, nil, err
	}
	return snap.providers, snap.activeSet, snap.quic, nil
}
