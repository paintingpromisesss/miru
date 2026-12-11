package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"time"
)

type MihomoStatus struct {
	Alive   bool   `json:"alive"`
	Version string `json:"version,omitempty"`
	API     string `json:"api"`
	Error   string `json:"error,omitempty"`
}

func (s *Server) ReloadMihomo() error {
	if s.apply != nil {
		if err := s.apply(); err != nil {
			return fmt.Errorf("apply failed")
		}
		return nil
	}
	if s.mode == "nikki" {
		return s.restartNikki()
	}
	url := fmt.Sprintf("%s/configs?force=true", s.mihomoAPI)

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
		req, err := http.NewRequest(http.MethodPut, url, bytes.NewReader(bodyBytes))
		if err != nil {
			return fmt.Errorf("cannot create controller reload request")
		}

		req.Header.Set("Content-Type", "application/json")
		if secret := s.controllerSecret(); secret != "" {
			req.Header.Set("Authorization", "Bearer "+secret)
		}

		resp, err := s.httpClient.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("Mihomo controller reload request failed")
			time.Sleep(300 * time.Millisecond)
			continue
		}

		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()

		if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNoContent {
			log.Printf("[Mihomo] Controller acknowledged reload")
			return nil
		}

		lastErr = fmt.Errorf("Mihomo controller returned HTTP %d", resp.StatusCode)
		time.Sleep(300 * time.Millisecond)
	}

	return lastErr
}

func (s *Server) controllerSecret() string {
	if s.mihomoSecret == "" && s.editor != nil {
		return s.editor.GetSecret()
	}
	return s.mihomoSecret
}

// requestControllerSecret captures the only configuration input status needs
// under the narrow transaction lock, before any controller I/O.
func (s *Server) requestControllerSecret() string {
	s.txMu.Lock()
	defer s.txMu.Unlock()
	return s.controllerSecret()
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
	return s.checkMihomo(ctx, s.controllerSecret())
}

func (s *Server) checkMihomo(ctx context.Context, secret string) MihomoStatus {
	status := MihomoStatus{
		Alive: false,
		API:   controllerAPIOrigin(s.mihomoAPI),
	}

	if s.mihomoAPI == "" {
		status.Error = "Mihomo API URL is not configured"
		return status
	}

	pingCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()

	url := s.mihomoAPI + "/version"
	req, err := http.NewRequestWithContext(pingCtx, http.MethodGet, url, nil)
	if err != nil {
		status.Error = "Invalid Mihomo API URL"
		return status
	}

	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}

	resp, err := s.httpClient.Do(req)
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

	status.Alive = true
	status.Version = "Connected"
	return status
}

func (s *Server) handleReload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "POST only")
		return
	}
	if err := s.preflightNikki(r.Context()); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}

	data, err := os.ReadFile(s.configPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Cannot read configuration for reload")
		return
	}
	cfg, err := readProviderConfig(data, s.mode)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.mode == "nikki" && s.editor != nil {
		if err := s.editor.ReloadFromDisk(); err != nil {
			writeError(w, http.StatusInternalServerError, "Cannot read Nikki configuration for reload")
			return
		}
	}
	cfg.references = nil
	if err := s.applyAndConfirm(providerChecks(providerConfig{}, cfg)); err != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("Mihomo reload failed: %v", err))
		return
	}

	writeJSON(w, http.StatusOK, SuccessResponse{
		Status:  "ok",
		Message: "Mihomo configuration reloaded successfully",
	})
}

func (s *Server) handleMihomoStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	status := s.checkMihomo(r.Context(), s.requestControllerSecret())
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleGlobalQuic(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"global_quic_blocked": s.editor.HasGlobalQuicRule(),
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
