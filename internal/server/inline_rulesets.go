package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"miru/internal/config"
)

func supportedInlineVersion(version string) bool {
	v := strings.TrimPrefix(strings.TrimSpace(version), "v")
	v, _, _ = strings.Cut(v, "+")
	stable, prerelease, _ := strings.Cut(v, "-")
	fields := strings.Split(stable, ".")
	if len(fields) != 3 {
		return false
	}
	var n [3]uint64
	for i, s := range fields {
		parsed, err := strconv.ParseUint(s, 10, 32)
		if err != nil {
			return false
		}
		n[i] = parsed
	}
	if prerelease != "" {
		return false
	}
	return n[0] > 1 || n[0] == 1 && (n[1] > 19 || n[1] == 19 && n[2] >= 1)
}

func (s *Server) handleInlineRulesets(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		name := strings.TrimSpace(r.URL.Query().Get("name"))
		snap, err := s.readSnapshot()
		if err != nil {
			writeError(w, 500, "Cannot read inline rulesets")
			return
		}
		for _, entry := range snap.providers {
			if entry.Name != name || entry.Type != "inline" {
				continue
			}
			w.Header().Set("Cache-Control", "no-store")
			if r.Method == http.MethodHead {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				return
			}
			writeJSON(w, 200, map[string]any{"name": entry.Name, "payload": entry.Payload, "revision": revisionToken(snap.sourceDigest)})
			return
		}
		writeError(w, 404, "Inline ruleset not found")
		return
	}
	if r.Method != http.MethodPost && r.Method != http.MethodPut && r.Method != http.MethodDelete {
		w.Header().Set("Allow", "GET, HEAD, POST, PUT, DELETE")
		writeError(w, 405, "Method not allowed")
		return
	}
	if s.editor == nil {
		writeError(w, 503, "Configuration is unavailable")
		return
	}
	if r.Method == http.MethodDelete {
		name := strings.TrimSpace(r.URL.Query().Get("name"))
		if !s.hasInlineProvider(name) {
			writeError(w, 404, "Inline ruleset not found")
			return
		}
		if err := s.clearInlineRoute(name); err != nil {
			writeError(w, 400, err.Error())
			return
		}
		if err := s.editor.RemoveRuleProvider(name); err != nil {
			writeError(w, 400, err.Error())
			return
		}
		s.finishInlineEdit(w)
		return
	}
	var req struct {
		Name    string       `json:"name"`
		Payload *[]string    `json:"payload"`
		Route   *inlineRoute `json:"route"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "Invalid inline ruleset JSON")
		return
	}
	name := strings.TrimSpace(req.Name)
	if req.Payload == nil && (r.Method == http.MethodPost || req.Route == nil) {
		writeError(w, 400, "Inline payload is required")
		return
	}
	if req.Payload != nil {
		if err := config.ValidateInlinePayload(*req.Payload); err != nil {
			writeError(w, 400, err.Error())
			return
		}
	}
	if req.Route != nil {
		if req.Route.Enabled == nil {
			writeError(w, 400, "Route enabled state is required")
			return
		}
		if req.Route.Index != nil {
			if *req.Route.Index < 0 {
				writeError(w, 400, "Placement must be a non-negative original index")
				return
			}
			if !s.requireRulePosition(w, r, *req.Route.Index, true) {
				return
			}
		}
	}
	if req.Payload == nil && !s.hasInlineProvider(name) {
		writeError(w, 404, "Inline ruleset not found")
		return
	}
	status := s.CheckMihomo(r.Context())
	if !supportedInlineVersion(status.Version) {
		writeError(w, 409, "Inline rulesets require a reachable Mihomo v1.19.1 or later")
		return
	}
	if req.Payload != nil {
		err := s.editor.StoreInlineRuleset(name, *req.Payload, r.Method == http.MethodPost)
		switch {
		case errors.Is(err, config.ErrInlineProviderNotFound):
			writeError(w, 404, err.Error())
			return
		case errors.Is(err, config.ErrRuleProviderExists):
			writeError(w, 409, err.Error())
			return
		case err != nil:
			writeError(w, 400, err.Error())
			return
		}
	}
	if req.Route != nil {
		if err := s.setInlineRoute(name, *req.Route); err != nil {
			writeError(w, 400, err.Error())
			return
		}
	}
	s.finishInlineEdit(w)
}

func (s *Server) finishInlineEdit(w http.ResponseWriter) {
	if err := s.editor.Save(); err != nil {
		writeError(w, 500, "Could not stage inline ruleset")
		return
	}
	writeJSON(w, 200, SuccessResponse{Status: "ok", Message: "Inline ruleset saved"})
}

// enabled is required; false explicitly disables every direct route for this provider.
// A missing route object leaves all routes unchanged, including duplicates.
type inlineRoute struct {
	Enabled    *bool  `json:"enabled"`
	ProxyGroup string `json:"proxy_group"`
	Index      *int   `json:"index"`
	BlockQUIC  *bool  `json:"block_quic"`
}

func (s *Server) hasInlineProvider(name string) bool {
	for _, p := range s.editor.GetRuleProviders() {
		if p.Name == name {
			return p.Type == "inline"
		}
	}
	return false
}
func (s *Server) clearInlineRoute(name string) error {
	settings, global := s.editor.AutomaticQuicSettings()
	if s.editor.HasRuleSetRoute(name) {
		if err := s.editor.RemoveRule(name); err != nil {
			return err
		}
	}
	delete(settings, name)
	return s.editor.ReconcileQuic(settings, global)
}
func (s *Server) setInlineRoute(name string, route inlineRoute) error {
	if !*route.Enabled {
		if route.ProxyGroup != "" || route.Index != nil || route.BlockQUIC != nil {
			return errors.New("Disabled routes do not take a target, position or QUIC setting")
		}
		return s.clearInlineRoute(name)
	}
	target := strings.TrimSpace(route.ProxyGroup)
	if !slices.Contains(s.routingTargets(), target) {
		return errors.New("Choose a known routing target")
	}
	settings, global := s.editor.AutomaticQuicSettings()
	if err := s.editor.EditRuleSetRoute(name, target, nil, optionalIndex(route.Index), nil); err != nil {
		return err
	}
	if route.BlockQUIC != nil {
		settings[name] = *route.BlockQUIC
	}
	return s.editor.ReconcileQuic(settings, global)
}
