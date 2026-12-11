package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"miru/internal/config"
)

type AddRuleRequest struct {
	Name       string `json:"name"`
	Catalog    string `json:"catalog,omitempty"`
	Item       string `json:"item,omitempty"`
	Behavior   string `json:"behavior"`
	Format     string `json:"format"`
	URL        string `json:"url"`
	ProxyGroup string `json:"proxy_group"`
	Path       string `json:"path"`
	BlockQUIC  bool   `json:"block_quic"`
	Interval   int    `json:"interval"`
	NoResolve  bool   `json:"no_resolve"`
	Index      *int   `json:"index,omitempty"`
}

type EditRuleRequest struct {
	Name       string `json:"name"`
	ProxyGroup string `json:"proxy_group"`
	BlockQUIC  *bool  `json:"block_quic,omitempty"`
	URL        string `json:"url,omitempty"`
	Behavior   string `json:"behavior,omitempty"`
	Format     string `json:"format,omitempty"`
	RouteIndex *int   `json:"route_index,omitempty"`
	NoResolve  *bool  `json:"no_resolve,omitempty"`
	Index      *int   `json:"index,omitempty"`
}

func optionalIndex(index *int) int {
	if index == nil {
		return -1
	}
	return *index
}

func (s *Server) handleRules(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		s.handleAddRule(w, r)
	case http.MethodPut:
		s.handleEditRule(w, r)
	case http.MethodDelete:
		s.handleDeleteRule(w, r)
	default:
		writeError(w, http.StatusMethodNotAllowed, "Only POST, PUT or DELETE allowed on /api/rules")
	}
}

func (s *Server) handleAddRule(w http.ResponseWriter, r *http.Request) {
	var req AddRuleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON request body")
		return
	}

	req.Name = strings.TrimSpace(req.Name)
	req.Catalog = strings.TrimSpace(req.Catalog)
	req.Item = strings.TrimSpace(req.Item)
	req.ProxyGroup = strings.TrimSpace(req.ProxyGroup)
	req.URL = strings.TrimSpace(req.URL)
	req.Path = strings.TrimSpace(req.Path)

	if !validRuleName(req.Name) {
		writeError(w, http.StatusBadRequest, "Invalid rule name")
		return
	}
	if req.ProxyGroup == "" {
		writeError(w, http.StatusBadRequest, "Target proxy_group is required")
		return
	}
	if req.Catalog != "" || req.Item != "" {
		if req.Catalog == "" || req.Item == "" {
			writeError(w, http.StatusBadRequest, "Catalog preset requires catalog and item")
			return
		}
		if req.URL != "" || req.Path != "" {
			writeError(w, http.StatusBadRequest, "Catalog preset source is resolved by the server")
			return
		}
		item, status, msg := s.resolveCatalogItem(req.Catalog, req.Item)
		if status != 0 {
			writeError(w, status, msg)
			return
		}
		req.URL = item.URL
		req.Behavior = item.Behavior
		req.Format = item.Format
	}
	if req.URL == "" {
		writeError(w, http.StatusBadRequest, "Ruleset URL is required")
		return
	}

	if req.Behavior == "" {
		if strings.Contains(strings.ToLower(req.Name), "geoip") {
			req.Behavior = "ipcidr"
		} else {
			req.Behavior = "domain"
		}
	}
	if req.Format == "" {
		req.Format = "mrs"
	}
	if req.Behavior == "classical" && req.Format == "mrs" {
		writeError(w, http.StatusBadRequest, "MRS does not support classical rules")
		return
	}
	explicitPath := req.Path != ""
	if !explicitPath {
		ext := ruleExtension(req.Format)
		if ext == "" {
			writeError(w, http.StatusBadRequest, "Unsupported rule format")
			return
		}
		path, err := s.defaultRuleCachePath(req.Name + ext)
		if err != nil {
			writeError(w, http.StatusBadRequest, errRuleCachePath.Error())
			return
		}
		req.Path = path
	}
	if err := s.validateRuleCachePath(req.Path); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	provEntry := config.RuleProviderEntry{
		Name:     req.Name,
		Type:     "http",
		Behavior: req.Behavior,
		Format:   req.Format,
		URL:      req.URL,
		Path:     req.Path,
		Interval: req.Interval,
	}
	if err := config.ValidateRuleProvider(provEntry); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// A provider may already be registered without a routing directive.
	// Reuse only an exact matching provider, never overwrite unrelated lists.
	reuse := false
	for _, p := range s.editor.GetRuleProviders() {
		if p.Name != req.Name {
			continue
		}
		if p.Type != "http" || sourceOf(p) != sourceOf(provEntry) {
			writeError(w, http.StatusConflict, "Rule provider name belongs to a different ruleset")
			return
		}
		if err := config.ValidateRuleProvider(p); err != nil {
			writeError(w, http.StatusBadRequest, "Existing rule provider is invalid: "+err.Error())
			return
		}
		if p.Path != "" {
			if err := s.validateRuleCachePath(p.Path); err != nil {
				writeError(w, http.StatusBadRequest, "Existing rule provider path is invalid")
				return
			}
		}
		reuse = true
	}
	if !reuse {
		if err := s.cachePathFree(provEntry.Path); errors.Is(err, errCacheClaimed) {
			if explicitPath {
				writeError(w, http.StatusConflict, err.Error())
				return
			}
			provEntry.Path, err = s.freshCachePath(provEntry.Format)
			if err != nil {
				writeError(w, http.StatusConflict, "Cannot allocate an unused cache path")
				return
			}
		} else if err != nil {
			writeError(w, http.StatusBadRequest, errRuleCachePath.Error())
			return
		}
		if err := s.editor.AddRuleProvider(provEntry); err != nil {
			if strings.Contains(err.Error(), "already exists") {
				writeError(w, http.StatusConflict, err.Error())
				return
			}
			writeError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to add rule-provider: %v", err))
			return
		}
	}

	settings, global := s.editor.AutomaticQuicSettings()
	var flag *bool
	if req.NoResolve {
		flag = &req.NoResolve
	}
	if err := s.editor.EditRuleSetRoute(req.Name, req.ProxyGroup, nil, optionalIndex(req.Index), flag); err != nil {
		if !reuse {
			_ = s.editor.RemoveRuleProvider(req.Name)
		}
		if errors.Is(err, config.ErrRuleSelection) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		if errors.Is(err, config.ErrRulePlacement) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to add rule line: %v", err))
		return
	}

	if req.BlockQUIC {
		if !s.editor.HasRuleSetRoute(req.Name) {
			writeError(w, http.StatusBadRequest, "Add a route before enabling QUIC for it")
			return
		}
		settings[req.Name] = true
	}
	if err := s.editor.ReconcileQuic(settings, global); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to reconcile QUIC rules: %v", err))
		return
	}

	if err := s.editor.Save(); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to save config: %v", err))
		return
	}

	s.asyncReloadMihomo("add rule " + req.Name)

	writeJSON(w, http.StatusOK, SuccessResponse{
		Status:  "ok",
		Message: fmt.Sprintf("Rule %q added for group %q and Mihomo reloaded", req.Name, req.ProxyGroup),
	})
}

func (s *Server) handleEditRule(w http.ResponseWriter, r *http.Request) {
	var req EditRuleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON request body")
		return
	}

	if req.RouteIndex != nil {
		if !s.requireRulePosition(w, r, *req.RouteIndex, false) {
			return
		}
	} else if req.Index != nil && *req.Index >= 0 && !s.requireRulePosition(w, r, *req.Index, true) {
		return
	}

	req.Name = strings.TrimSpace(req.Name)
	req.ProxyGroup = strings.TrimSpace(req.ProxyGroup)

	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "Rule name is required")
		return
	}

	req.URL = strings.TrimSpace(req.URL)
	req.Behavior = strings.TrimSpace(req.Behavior)
	req.Format = strings.TrimSpace(req.Format)
	var current config.RuleProviderEntry
	for _, p := range s.editor.GetRuleProviders() {
		if p.Name != req.Name {
			continue
		}
		if p.Type == "inline" {
			// Routes edits a single scalar; payload/source edits belong to the
			// inline endpoint and must never allocate or patch a file cache.
			if req.URL != "" || req.Format != "" || req.Behavior != "" {
				writeError(w, 400, "Inline providers do not accept source settings in the route editor")
				return
			}
			if req.ProxyGroup != "" && !slices.Contains(s.routingTargets(), req.ProxyGroup) {
				writeError(w, 400, "Choose a known routing target")
				return
			}
			break
		}
		if err := config.ValidateRuleProvider(p); err != nil {
			writeError(w, http.StatusBadRequest, "Existing rule provider is invalid: "+err.Error())
			return
		}
		if p.Path != "" {
			if err := s.validateRuleCachePath(p.Path); err != nil {
				writeError(w, http.StatusBadRequest, "Existing rule provider path is invalid")
				return
			}
		}
		current = p
		break
	}
	settings, global := s.editor.AutomaticQuicSettings()
	providerPatch := config.RuleProviderPatch{}
	if req.URL != "" {
		providerPatch.URL = config.StringPatch{Present: true, Value: req.URL}
	}
	if req.Behavior != "" {
		providerPatch.Behavior = config.StringPatch{Present: true, Value: req.Behavior}
	}
	if req.Format != "" {
		providerPatch.Format = config.StringPatch{Present: true, Value: req.Format}
	}
	if req.URL != "" || req.Behavior != "" || req.Format != "" {
		if current.Type == "http" {
			updated := current
			if req.URL != "" {
				updated.URL = req.URL
			}
			if req.Behavior != "" {
				updated.Behavior = req.Behavior
			}
			if req.Format != "" {
				updated.Format = req.Format
			}
			if sourceOf(current) != sourceOf(updated) {
				if err := config.ValidateRuleProvider(updated); err != nil {
					writeError(w, http.StatusBadRequest, err.Error())
					return
				}
				path, err := s.freshCachePath(updated.Format)
				if err != nil {
					writeError(w, http.StatusConflict, "Cannot allocate an unused cache path")
					return
				}
				providerPatch.Path = config.StringPatch{Present: true, Value: path}
			}
		}
		if err := s.editor.PatchRuleProvider(req.Name, providerPatch); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	if req.ProxyGroup != "" || req.RouteIndex != nil || req.NoResolve != nil || req.Index != nil {
		if err := s.editor.EditRuleSetRoute(req.Name, req.ProxyGroup, req.RouteIndex, optionalIndex(req.Index), req.NoResolve); err != nil {
			if errors.Is(err, config.ErrRuleSelection) {
				writeError(w, http.StatusConflict, err.Error())
				return
			}
			if errors.Is(err, config.ErrRulePlacement) {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			writeError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to update rule target: %v", err))
			return
		}
	}

	if req.BlockQUIC != nil {
		if *req.BlockQUIC {
			if !s.editor.HasRuleSetRoute(req.Name) {
				writeError(w, http.StatusBadRequest, "Add a route before enabling QUIC for it")
				return
			}
			settings[req.Name] = true
		} else {
			delete(settings, req.Name)
		}
	}
	if err := s.editor.ReconcileQuic(settings, global); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to reconcile QUIC rules: %v", err))
		return
	}

	if err := s.editor.Save(); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to save config: %v", err))
		return
	}

	s.asyncReloadMihomo("edit rule " + req.Name)

	writeJSON(w, http.StatusOK, SuccessResponse{
		Status:  "ok",
		Message: fmt.Sprintf("Rule %q updated successfully", req.Name),
	})
}

func (s *Server) handleDeleteRule(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		name = strings.TrimSpace(r.URL.Query().Get("provider"))
	}
	if !validRuleName(name) {
		writeError(w, http.StatusBadRequest, "Query parameter 'name' or 'provider' required")
		return
	}

	deleteFileParam := strings.ToLower(r.URL.Query().Get("delete_file"))
	deleteFile := deleteFileParam == "true" || deleteFileParam == "1"

	var removed *config.RuleProviderEntry
	for _, p := range s.editor.GetRuleProviders() {
		if p.Name == name {
			entry := p
			removed = &entry
			break
		}
	}

	settings, global := s.editor.AutomaticQuicSettings()
	delete(settings, name)
	ruleErr := s.editor.RemoveRule(name)
	provErr := s.editor.RemoveRuleProvider(name)

	if ruleErr != nil && provErr != nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("Rule or provider %q not found", name))
		return
	}
	if err := s.editor.ReconcileQuic(settings, global); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to reconcile QUIC rules: %v", err))
		return
	}

	if err := s.editor.Save(); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to save config: %v", err))
		return
	}
	s.asyncReloadMihomo("delete rule " + name)

	message := fmt.Sprintf("Rule %q removed and Mihomo reloaded", name)
	if deleteFile {
		message += "; cache retained"
		if removed != nil {
			if key, err := s.unsharedRuleCacheKey(*removed, s.editor.GetRuleProviders()); err == nil && key != "" {
				s.pendingDeletes = append(s.pendingDeletes, key)
				message = fmt.Sprintf("Rule %q removed and Mihomo reloaded; unshared cache queued for removal", name)
			}
		}
	}
	writeJSON(w, http.StatusOK, SuccessResponse{
		Status:  "ok",
		Message: message,
	})
}
