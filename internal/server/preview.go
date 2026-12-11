package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"miru/internal/config"
	"miru/internal/mrs"
	"miru/internal/urlpolicy"
)

type RulePreviewResponse struct {
	Name   string   `json:"name"`
	Source string   `json:"source"` // "local" or "remote"
	Type   string   `json:"type"`   // "domain", "ipcidr", "classical"
	Count  int      `json:"count"`
	Rules  []string `json:"rules"`
}

type RulePreviewRequest struct {
	Catalog  string `json:"catalog"`
	Item     string `json:"item"`
	Provider string `json:"provider"`
	URL      string `json:"url"`
	Path     string `json:"path"`
}

func (s *Server) handleRulePreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeError(w, http.StatusMethodNotAllowed, "POST only")
		return
	}

	var req RulePreviewRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON request body")
		return
	}
	req.Catalog = strings.TrimSpace(req.Catalog)
	req.Item = strings.TrimSpace(req.Item)
	req.Provider = strings.TrimSpace(req.Provider)
	req.URL = strings.TrimSpace(req.URL)
	req.Path = strings.TrimSpace(req.Path)

	if req.URL != "" || req.Path != "" {
		writeError(w, http.StatusBadRequest, "Preview accepts a catalog item or rule-provider selector only")
		return
	}
	if req.Provider != "" {
		if req.Catalog != "" || req.Item != "" {
			writeError(w, http.StatusBadRequest, "Preview accepts exactly one source selector")
			return
		}
	} else if req.Catalog == "" || req.Item == "" {
		writeError(w, http.StatusBadRequest, "Preview requires catalog and item, or provider")
		return
	}

	var data []byte
	var source, name, rawURL string
	var declaredMRS bool

	if req.Provider != "" {
		name = req.Provider
		provider, err := s.previewRuleProvider(req.Provider)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Cannot read configuration")
			return
		}
		if provider == nil {
			writeError(w, http.StatusNotFound, "Unknown rule-provider selection")
			return
		}
		if provider.Type == "file" {
			if r.Context().Err() != nil {
				return
			}
			b, err := s.readConfiguredRuleCache(provider.Path)
			if r.Context().Err() != nil {
				return
			}
			if err != nil || len(b) == 0 {
				writeError(w, http.StatusNotFound, "Rule-provider source is not available")
				return
			}
			data = b
			source = "local"
			declaredMRS = (provider.ExplicitFormat && strings.EqualFold(provider.Format, "mrs")) || hasMRSSuffix(provider.Path)
		} else {
			rawURL = provider.URL
			declaredMRS = provider.ExplicitFormat && strings.EqualFold(provider.Format, "mrs")
		}
	} else {
		item, status, msg := s.resolveCatalogItem(req.Catalog, req.Item)
		if status != 0 {
			writeError(w, status, msg)
			return
		}
		name = item.Name
		if name == "" {
			name = filepath.Base(item.Path)
		}
		rawURL = item.URL
		declaredMRS = strings.EqualFold(item.Format, "mrs") || hasMRSSuffix(item.Path)
	}

	if len(data) == 0 {
		if rawURL == "" {
			writeError(w, http.StatusNotFound, "Selected source has no ruleset URL")
			return
		}

		target, err := urlpolicy.ParsePublic(rawURL)
		if err != nil {
			writeError(w, http.StatusBadRequest, "Invalid or disallowed ruleset URL")
			return
		}
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target.String(), nil)
		if err != nil {
			writeError(w, http.StatusBadRequest, "Invalid or disallowed ruleset URL")
			return
		}
		req.Header.Set("User-Agent", "Miru/1.0")

		client := s.previewHTTPClient()
		resp, err := client.Do(req)
		if err != nil {
			writeError(w, http.StatusBadGateway, "Failed to fetch ruleset from the selected source")
			return
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			writeError(w, http.StatusBadGateway, fmt.Sprintf("Remote server returned HTTP %d", resp.StatusCode))
			return
		}

		b, err := io.ReadAll(io.LimitReader(resp.Body, maxPreviewBytes+1))
		if r.Context().Err() != nil {
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Failed to read remote rule")
			return
		}

		if len(b) > maxPreviewBytes {
			writeError(w, http.StatusRequestEntityTooLarge, "Ruleset exceeds preview limit")
			return
		}
		data = b
		source = "remote"
		declaredMRS = declaredMRS || hasMRSSuffix(req.URL.Path)
		if resp.Request != nil {
			declaredMRS = declaredMRS || hasMRSSuffix(resp.Request.URL.Path)
		}
	}

	decode := mrs.DecodeAny
	if declaredMRS {
		decode = mrs.DecodeMRS
	}
	if r.Context().Err() != nil {
		return
	}
	decoded, err := decode(data)
	if r.Context().Err() != nil {
		return
	}
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("Failed to decode ruleset: %v", err))
		return
	}

	writeJSON(w, http.StatusOK, RulePreviewResponse{
		Name:   name,
		Source: source,
		Type:   string(decoded.Type),
		Count:  len(decoded.Rules),
		Rules:  decoded.Rules,
	})
}

// previewRuleProvider reloads and copies only the selected provider while the
// transaction lock is held, so no editor state is read during I/O or response.
func (s *Server) previewRuleProvider(name string) (*config.RuleProviderEntry, error) {
	s.txMu.Lock()
	defer s.txMu.Unlock()
	if s.editor == nil {
		return nil, nil
	}
	if err := s.editor.ReloadFromDisk(); err != nil {
		return nil, err
	}
	for _, p := range s.editor.GetRuleProviders() {
		if p.Name == name {
			entry := p
			return &entry, nil
		}
	}
	return nil, nil
}

func hasMRSSuffix(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".mrs")
}
