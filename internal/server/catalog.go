package server

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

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
	HasDiff      bool   `json:"has_diff"`
	DiskSize     int64  `json:"disk_size,omitempty"`
}

func cleanURL(u string) string {
	u = strings.TrimSpace(u)
	u = strings.TrimSuffix(u, "/")
	return u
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
		return s.catalog, "default", s.catalog != nil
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
	selected := s.catalog
	catalogID := "default"
	if source := query.Get("source"); source != "" && source != "default" {
		var ok bool
		selected, ok = s.catalogs[source]
		if !ok {
			writeError(w, http.StatusBadRequest, "Unknown catalog")
			return
		}
		catalogID = source
	}
	if selected == nil {
		writeError(w, http.StatusServiceUnavailable, "Catalog unavailable")
		return
	}
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		return
	}

	// The admin listener protects POST. Refresh never enters a config transaction.
	var refreshFailed bool
	if refresh {
		refreshFailed = selected.Refresh(r.Context()) != nil
		if r.Context().Err() != nil {
			return
		}
	}
	snapshot := selected.Snapshot()
	const refreshWarning = "Catalog refresh failed"
	if refreshFailed && snapshot.LoadedAt.IsZero() {
		writeError(w, http.StatusBadGateway, refreshWarning)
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

	diskFiles := make(map[string]int64)
	root, _ := s.openRuleCache()
	if root != nil {
		defer root.Close()
		entries, _ := fs.ReadDir(root.FS(), ".")
		for _, entry := range entries {
			if !entry.IsDir() {
				if info, err := root.Lstat(entry.Name()); err == nil && info.Mode().IsRegular() {
					diskFiles[strings.ToLower(entry.Name())] = info.Size()
				}
			}
		}
	}

	items := make([]CatalogItemResponse, len(snapshot.Files))
	for i, f := range snapshot.Files {
		cleanName := f.Name
		// Identify the provider, not just a same-named catalog item.
		// A registered provider (or an existing cache) is not an active route.
		var matchedProv *config.RuleProviderEntry
		for _, prov := range providers {
			if f.Behavior != "" && prov.Behavior != f.Behavior {
				continue
			}
			matches := f.URL != "" && prov.URL != "" && cleanURL(f.URL) == cleanURL(prov.URL)
			if !matches && (f.URL == "" || prov.URL == "") {
				matches = prov.Name == f.Name || prov.Name == f.Category+"-"+f.Name
			}
			if !matches {
				continue
			}
			if matchedProv == nil || (activeSet[prov.Name] && !activeSet[matchedProv.Name]) {
				p := prov
				matchedProv = &p
			}
		}
		providerName, appliedName := "", ""
		isApplied := false
		if matchedProv != nil {
			providerName = matchedProv.Name
			isApplied = activeSet[providerName]
			if isApplied {
				appliedName = providerName
			}
		}

		var downloaded bool
		var hasDiff bool
		var diskSize int64

		if root != nil && matchedProv != nil {
			if key, err := s.ruleCacheKey(matchedProv.Path); err == nil {
				if info, err := root.Stat(key); err == nil && info.Mode().IsRegular() {
					downloaded = true
					diskSize = info.Size()
					hasDiff = f.Size > 0 && diskSize != int64(f.Size)
				}
			}
		}
		candidates := make([]string, 0, 5)
		if matchedProv != nil {
			if matchedProv.Path != "" {
				candidates = append(candidates, filepath.Base(matchedProv.Path))
			}
			candidates = append(candidates, matchedProv.Name)
		}
		candidates = append(candidates, cleanName)
		if f.Path != "" {
			candidates = append(candidates, filepath.Base(f.Path))
		}
		if f.Category != "" {
			candidates = append(candidates, f.Category+"-"+cleanName)
		}

		for _, cand := range candidates {
			if downloaded {
				break
			}
			if ok, sz, diff := checkDiskCandidate(cand, diskFiles, f.Size); ok {
				downloaded = true
				diskSize = sz
				hasDiff = diff
				break
			}
		}

		items[i] = CatalogItemResponse{
			ID:           catalogItemID(catalogID, snapshot.Generation, f),
			Name:         cleanName,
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
			Downloaded:   downloaded,
			HasDiff:      hasDiff,
			DiskSize:     diskSize,
		}
	}

	var loadedAt, warning string
	if !snapshot.LoadedAt.IsZero() {
		loadedAt = snapshot.LoadedAt.Format("2006-01-02 15:04:05")
	}
	if refreshFailed || snapshot.Failed {
		warning = refreshWarning
	}

	resp := map[string]interface{}{
		"items":      items,
		"count":      len(items),
		"catalog_id": catalogID,
		"loaded_at":  loadedAt,
		"stale":      snapshot.Stale,
		"warning":    warning,
	}

	if r.Context().Err() != nil {
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) catalogConfigStatus() ([]config.RuleProviderEntry, map[string]bool, map[string]bool, error) {
	// Keep the lock only while reloading and collecting config-derived status.
	s.txMu.Lock()
	defer s.txMu.Unlock()
	if s.editor == nil {
		return nil, nil, nil, nil
	}
	if err := s.editor.ReloadFromDisk(); err != nil {
		return nil, nil, nil, err
	}
	active := make(map[string]bool)
	quic := make(map[string]bool)
	for _, name := range s.editor.GetRuleSetNames() {
		active[name] = true
		quic[name] = s.editor.HasQuicRule(name)
	}
	return s.editor.GetRuleProviders(), active, quic, nil
}

func checkDiskCandidate(cand string, diskFiles map[string]int64, repoSize int) (found bool, diskSize int64, hasDiff bool) {
	if cand == "" || cand == ".mrs" {
		return false, 0, false
	}
	cand = strings.ToLower(cand)
	if !strings.HasSuffix(cand, ".mrs") && !strings.Contains(cand, ".") {
		cand += ".mrs"
	}
	if sz, ok := diskFiles[cand]; ok {
		return true, sz, repoSize > 0 && sz != int64(repoSize)
	}
	return false, 0, false
}
