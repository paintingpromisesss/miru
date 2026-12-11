package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type MihomoStatus struct {
	Alive   bool   `json:"alive"`
	Version string `json:"version,omitempty"`
	API     string `json:"api"`
	Error   string `json:"error,omitempty"`
}

const applyTimeout = 65 * time.Second

func (s *Server) reloadStandalone(ctx context.Context) error {
	connection := s.operationConnection(ctx)

	payload := map[string]interface{}{
		"path":  s.configPath,
		"force": true,
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal reload payload: %w", err)
	}

	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		req, err := connection.request(ctx, http.MethodPut, "/configs?force=true", strings.NewReader(string(bodyBytes)))
		if err != nil {
			return fmt.Errorf("cannot create controller reload request")
		}

		req.Header.Set("Content-Type", "application/json")
		resp, err := s.controllerDo(req)
		if err != nil {
			lastErr = fmt.Errorf("Mihomo controller reload request failed")
		} else {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			resp.Body.Close()

			if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNoContent {
				log.Printf("[Mihomo] Controller acknowledged reload")
				return nil
			}

			lastErr = fmt.Errorf("Mihomo controller returned HTTP %d", resp.StatusCode)
		}
		if attempt < 3 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(300 * time.Millisecond):
			}
		}
	}
	return lastErr
}

// controllerAPIOrigin returns only the scheme and authority so read responses
// cannot carry a controller secret embedded in userinfo, path, or query.
func controllerAPIOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func (s *Server) CheckMihomo(ctx context.Context) MihomoStatus {
	snap := s.published.Load()
	// A status poll never inspects the editable YAML. Nikki's independently
	// generated run file may appear or be replaced without an admin request.
	if s.mode == "nikki" && s.effectivePath != "" {
		f, e := optionalStat(s.effectivePath)
		if e != nil {
			return MihomoStatus{Error: "Cannot read controller configuration"}
		}
		if snap == nil || !sameGeneration(snap.effective, f) {
			var err error
			snap, err = s.readSnapshot()
			if err != nil {
				return MihomoStatus{Error: "Cannot read controller configuration"}
			}
		}
	}
	return s.checkMihomo(ctx, s.connectionFor(snap))
}

func (s *Server) checkMihomo(ctx context.Context, c controllerConnection) MihomoStatus {
	status := MihomoStatus{
		Alive: false,
		API:   controllerAPIOrigin(c.origin),
	}

	if c.origin == "" {
		status.Error = "Mihomo API URL is not configured"
		return status
	}

	pingCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()

	req, err := c.request(pingCtx, http.MethodGet, "/version", nil)
	if err != nil {
		status.Error = "Invalid Mihomo API URL"
		return status
	}

	resp, err := s.controllerDo(req)
	if err != nil {
		status.Error = "Unreachable"
		return status
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		status.Error = "Unauthorized (invalid secret)"
		return status
	}

	if resp.StatusCode != http.StatusOK {
		status.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return status
	}

	var res struct {
		Version string `json:"version"`
		Meta    bool   `json:"meta"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err == nil && res.Version != "" {
		status.Alive = true
		status.Version = res.Version
		return status
	}

	status.Error = "Invalid Mihomo version response"
	return status
}

func (s *Server) handleReload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "POST only")
		return
	}
	op := operationFrom(r.Context())
	if s.mode == "nikki" {
		op.selection("nikki_restart", "manual_request")
	} else {
		op.selection("standalone_reload", "manual_request")
	}
	op.step("preflight")
	if err := s.preflightNikki(r.Context()); err != nil {
		op.failure("uci_conflict")
		writeError(w, http.StatusConflict, err.Error())
		return
	}

	op.step("revision")
	data, err := os.ReadFile(s.configPath)
	if err != nil {
		op.failure("source_unavailable")
		writeError(w, http.StatusInternalServerError, "Cannot read configuration for reload")
		return
	}
	op.revisionBytes(data)
	op.step("validate")
	cfg, err := readProviderConfig(data, s.mode)
	if err != nil {
		op.failure("invalid_profile")
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := verifyCurrentFile(s.configPath, data); err != nil {
		op.failAt("revision", "revision_conflict")
		revisionConflict(w)
		return
	}
	cfg.references = nil
	checks := providerChecks(providerConfig{}, cfg)
	if err := s.applyAndConfirmRevision(checks, nil, data, op); err != nil {
		setApplyFailure(w.Header(), err)
		writeError(w, http.StatusBadGateway, fmt.Sprintf("Mihomo reload failed: %v", err))
		return
	}
	if err := verifyCurrentFile(s.configPath, data); err != nil {
		op.failAt("revision", "revision_conflict")
		revisionConflict(w)
		return
	}
	setApplyEvidence(w.Header(), len(checks))

	writeJSON(w, http.StatusOK, SuccessResponse{
		Status:  "ok",
		Message: "Mihomo configuration reloaded successfully",
	})
}

func (s *Server) handleMihomoStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(200)
		return
	}
	status := s.CheckMihomo(r.Context())
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleGlobalQuic(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		snap, err := s.readSnapshot()
		if err != nil {
			writeError(w, 500, "Cannot read configuration")
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"global_quic_blocked": snap.global,
		})
		return
	}

	if r.Method != http.MethodPost && r.Method != http.MethodPut {
		writeError(w, http.StatusMethodNotAllowed, "Only GET, POST or PUT allowed on /api/quic/global")
		return
	}

	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON body")
		return
	}

	settings, _ := s.editor.AutomaticQuicSettings()
	if err := s.editor.ReconcileQuic(settings, req.Enabled); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to update global QUIC rule: %v", err))
		return
	}

	if err := s.editor.Save(); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to save config: %v", err))
		return
	}

	s.asyncReloadMihomo("global QUIC toggle")

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":              "ok",
		"global_quic_blocked": req.Enabled,
	})
}

// All mutations are applied synchronously by guard before success is returned.
func (s *Server) asyncReloadMihomo(action string) {}
