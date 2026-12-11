package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"miru/internal/config"
)

// --- Proxy Groups API ---

func (s *Server) handleProxyGroups(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		var patch config.ProxyGroupPatch
		if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
			writeError(w, http.StatusBadRequest, "Invalid JSON body: "+err.Error())
			return
		}
		if err := s.editor.AddProxyGroup(patch); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.editor.Save(); err != nil {
			writeError(w, http.StatusInternalServerError, "Failed to save config: "+err.Error())
			return
		}
		name := strings.TrimSpace(*patch.Name)
		s.asyncReloadMihomo("add proxy-group " + name)
		writeJSON(w, http.StatusOK, SuccessResponse{Status: "ok", Message: fmt.Sprintf("Proxy group %q added", name)})

	case http.MethodPut:
		var req struct {
			OldName string `json:"old_name"`
			config.ProxyGroupPatch
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "Invalid JSON body: "+err.Error())
			return
		}
		targetName := strings.TrimSpace(req.OldName)
		if targetName == "" && req.Name != nil {
			targetName = strings.TrimSpace(*req.Name)
		}
		if targetName == "" {
			writeError(w, http.StatusBadRequest, "Target proxy group name is required")
			return
		}
		changed, err := s.editor.UpdateProxyGroup(targetName, req.ProxyGroupPatch)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if changed {
			if err := s.editor.Save(); err != nil {
				writeError(w, http.StatusInternalServerError, "Failed to save config: "+err.Error())
				return
			}
			s.asyncReloadMihomo("update proxy-group " + targetName)
		}
		if req.Name != nil {
			targetName = strings.TrimSpace(*req.Name)
		}
		writeJSON(w, http.StatusOK, SuccessResponse{Status: "ok", Message: fmt.Sprintf("Proxy group %q updated", targetName)})

	case http.MethodDelete:
		name := strings.TrimSpace(r.URL.Query().Get("name"))
		if name == "" {
			writeError(w, http.StatusBadRequest, "Parameter 'name' is required")
			return
		}
		if err := s.editor.DeleteProxyGroup(name); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.editor.Save(); err != nil {
			writeError(w, http.StatusInternalServerError, "Failed to save config: "+err.Error())
			return
		}
		s.asyncReloadMihomo("delete proxy-group " + name)
		writeJSON(w, http.StatusOK, SuccessResponse{Status: "ok", Message: fmt.Sprintf("Proxy group %q deleted", name)})

	default:
		writeError(w, http.StatusMethodNotAllowed, "Only POST, PUT, DELETE allowed")
	}
}

// --- Proxy Providers API ---

func (s *Server) handleProxyProviders(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		raw, err := decodeJSONObject(r)
		if err != nil {
			writeError(w, http.StatusBadRequest, "Invalid JSON body: "+err.Error())
			return
		}
		patch, err := config.DecodeProxyProviderPatch(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		entry := config.NormalizeProxyProvider(config.ProxyProviderFromPatch(patch))
		if err := config.ValidateProxyProvider(entry); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.validateProxyProviderPath(entry.Path); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.editor.AddProxyProvider(entry); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.editor.Save(); err != nil {
			writeError(w, http.StatusInternalServerError, "Failed to save config: "+err.Error())
			return
		}
		s.asyncReloadMihomo("add proxy-provider " + entry.Name)
		writeJSON(w, http.StatusOK, SuccessResponse{Status: "ok", Message: fmt.Sprintf("Proxy provider %q added", entry.Name)})

	case http.MethodPut:
		raw, err := decodeJSONObject(r)
		if err != nil {
			writeError(w, http.StatusBadRequest, "Invalid JSON body: "+err.Error())
			return
		}
		patch, err := config.DecodeProxyProviderPatch(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		targetName, err := rawStringField(raw, "old_name")
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if targetName == "" && patch.Name.Present && !patch.Name.Null {
			targetName = strings.TrimSpace(patch.Name.Value)
		}
		if targetName == "" {
			writeError(w, http.StatusBadRequest, "Target proxy provider name is required")
			return
		}
		for _, current := range s.editor.GetProxyProviders() {
			if !strings.EqualFold(current.Name, targetName) {
				continue
			}
			effective := config.OverlayProxyProvider(current, patch)
			if err := config.ValidateProxyProvider(effective); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			if err := s.validateProxyProviderPath(effective.Path); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			break
		}
		if err := s.editor.PatchProxyProvider(targetName, patch); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.editor.Save(); err != nil {
			writeError(w, http.StatusInternalServerError, "Failed to save config: "+err.Error())
			return
		}
		displayName := targetName
		if patch.Name.Present && !patch.Name.Null && strings.TrimSpace(patch.Name.Value) != "" {
			displayName = strings.TrimSpace(patch.Name.Value)
		}
		s.asyncReloadMihomo("update proxy-provider " + displayName)
		writeJSON(w, http.StatusOK, SuccessResponse{Status: "ok", Message: fmt.Sprintf("Proxy provider %q updated", displayName)})

	case http.MethodDelete:
		name := strings.TrimSpace(r.URL.Query().Get("name"))
		if name == "" {
			writeError(w, http.StatusBadRequest, "Parameter 'name' is required")
			return
		}
		if err := s.editor.DeleteProxyProvider(name); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.editor.Save(); err != nil {
			writeError(w, http.StatusInternalServerError, "Failed to save config: "+err.Error())
			return
		}
		s.asyncReloadMihomo("delete proxy-provider " + name)
		writeJSON(w, http.StatusOK, SuccessResponse{Status: "ok", Message: fmt.Sprintf("Proxy provider %q deleted", name)})

	default:
		writeError(w, http.StatusMethodNotAllowed, "Only POST, PUT, DELETE allowed")
	}
}

// --- Raw Rules API ---

func (s *Server) handleRawRules(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		var req struct {
			Rule  string `json:"rule"`
			Index *int   `json:"index,omitempty"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "Invalid JSON body: "+err.Error())
			return
		}
		if config.IsManagedQuicRule(req.Rule) {
			writeError(w, http.StatusBadRequest, "Automatic QUIC rules are managed; use the QUIC control instead")
			return
		}
		settings, global := s.editor.AutomaticQuicSettings()
		if err := s.editor.AddRuleRaw(req.Rule, optionalIndex(req.Index)); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.editor.ReconcileQuic(settings, global); err != nil {
			writeError(w, http.StatusInternalServerError, "Failed to reconcile QUIC rules: "+err.Error())
			return
		}
		if err := s.editor.Save(); err != nil {
			writeError(w, http.StatusInternalServerError, "Failed to save config: "+err.Error())
			return
		}
		s.asyncReloadMihomo("add raw rule")
		writeJSON(w, http.StatusOK, SuccessResponse{Status: "ok", Message: "Rule added successfully"})

	case http.MethodPut:
		var req struct {
			Index int    `json:"index"`
			Rule  string `json:"rule"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "Invalid JSON body: "+err.Error())
			return
		}
		if !s.requireRulePosition(w, r, req.Index, false) {
			return
		}
		rules := s.editor.GetRules()
		if req.Index >= 0 && req.Index < len(rules) && config.IsManagedQuicRule(rules[req.Index]) && rules[req.Index] != req.Rule {
			writeError(w, http.StatusBadRequest, "Automatic QUIC rules are managed; use the QUIC control instead")
			return
		}
		if config.IsManagedQuicRule(req.Rule) && (req.Index < 0 || req.Index >= len(rules) || rules[req.Index] != req.Rule) {
			writeError(w, http.StatusBadRequest, "Automatic QUIC rules are managed; use the QUIC control instead")
			return
		}
		settings, global := s.editor.AutomaticQuicSettings()
		changed, err := s.editor.UpdateRuleAt(req.Index, req.Rule)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if !changed {
			writeJSON(w, http.StatusOK, SuccessResponse{Status: "ok", Message: "Rule unchanged"})
			return
		}
		if err := s.editor.ReconcileQuic(settings, global); err != nil {
			writeError(w, http.StatusInternalServerError, "Failed to reconcile QUIC rules: "+err.Error())
			return
		}
		if err := s.editor.Save(); err != nil {
			writeError(w, http.StatusInternalServerError, "Failed to save config: "+err.Error())
			return
		}
		s.asyncReloadMihomo("update raw rule")
		writeJSON(w, http.StatusOK, SuccessResponse{Status: "ok", Message: "Rule updated successfully"})

	case http.MethodDelete:
		idxStr := strings.TrimSpace(r.URL.Query().Get("index"))
		if idxStr == "" {
			writeError(w, http.StatusBadRequest, "Parameter 'index' is required")
			return
		}
		idx, err := strconv.Atoi(idxStr)
		if err != nil {
			writeError(w, http.StatusBadRequest, "Invalid index: "+idxStr)
			return
		}
		if !s.requireRulePosition(w, r, idx, false) {
			return
		}
		rules := s.editor.GetRules()
		if idx >= 0 && idx < len(rules) && config.IsManagedQuicRule(rules[idx]) {
			writeError(w, http.StatusBadRequest, "Automatic QUIC rules are managed; use the QUIC control instead")
			return
		}
		settings, global := s.editor.AutomaticQuicSettings()
		if err := s.editor.DeleteRuleAt(idx); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.editor.ReconcileQuic(settings, global); err != nil {
			writeError(w, http.StatusInternalServerError, "Failed to reconcile QUIC rules: "+err.Error())
			return
		}
		if err := s.editor.Save(); err != nil {
			writeError(w, http.StatusInternalServerError, "Failed to save config: "+err.Error())
			return
		}
		s.asyncReloadMihomo(fmt.Sprintf("delete raw rule at %d", idx))
		writeJSON(w, http.StatusOK, SuccessResponse{Status: "ok", Message: fmt.Sprintf("Rule at index %d deleted", idx)})

	default:
		writeError(w, http.StatusMethodNotAllowed, "Only POST, PUT, DELETE allowed")
	}
}

func (s *Server) handleMoveRawRule(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "POST only")
		return
	}

	var req struct {
		From int `json:"from"`
		To   int `json:"to"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body: "+err.Error())
		return
	}

	if !s.requireRulePosition(w, r, req.From, false) {
		return
	}
	rules := s.editor.GetRules()
	if req.From >= 0 && req.From < len(rules) && config.IsManagedQuicRule(rules[req.From]) {
		writeError(w, http.StatusBadRequest, "Automatic QUIC rules are managed; use the QUIC control instead")
		return
	}
	settings, global := s.editor.AutomaticQuicSettings()
	if err := s.editor.MoveRule(req.From, req.To); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.editor.ReconcileQuic(settings, global); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to reconcile QUIC rules: "+err.Error())
		return
	}
	if err := s.editor.Save(); err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to save config: "+err.Error())
		return
	}
	s.asyncReloadMihomo(fmt.Sprintf("move rule from %d to %d", req.From, req.To))
	writeJSON(w, http.StatusOK, SuccessResponse{Status: "ok", Message: fmt.Sprintf("Rule moved from %d to %d", req.From, req.To)})
}
