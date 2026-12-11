package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"miru/internal/config"
	"miru/internal/urlpolicy"
)

type RulePreviewResponse struct {
	Name    string   `json:"name"`
	Source  string   `json:"source"` // "local", "remote", or "inline"
	Type    string   `json:"type"`   // "domain", "ipcidr", "classical"
	Count   int      `json:"count"`
	Rules   []string `json:"rules"`
	Matched int      `json:"matched"`
	Offset  int      `json:"offset"`
	Limit   int      `json:"limit"`
	Version string   `json:"version"`
}

type RulePreviewRequest struct {
	Catalog  string `json:"catalog"`
	Item     string `json:"item"`
	Provider string `json:"provider"`
	URL      string `json:"url"`
	Path     string `json:"path"`
	Search   string `json:"search,omitempty"`
	Offset   int    `json:"offset,omitempty"`
	Limit    int    `json:"limit,omitempty"`
	Version  string `json:"version,omitempty"`
}

func (s *Server) handleRulePreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeError(w, http.StatusMethodNotAllowed, "POST only")
		return
	}

	if r.Context().Err() != nil {
		return
	}
	select {
	case s.previewSlots <- struct{}{}:
		defer func() { <-s.previewSlots }()
	default:
		w.Header().Set("Retry-After", "1")
		writeError(w, http.StatusTooManyRequests, "Too many concurrent previews")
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

	export := r.URL.Path == "/api/rules/preview/export"
	if req.Offset < 0 || req.Limit < 0 || len(req.Search) > 256 || len(req.Version) > 64 || req.Offset > 0 && req.Version == "" {
		writeError(w, http.StatusBadRequest, "Invalid page, search, or missing source version")
		return
	}
	if export && (req.Offset != 0 || req.Limit != 0 || req.Search != "") {
		writeError(w, http.StatusBadRequest, "Export takes a source selector and optional version, not a page or filter")
		return
	}
	var formatHint, binding string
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
		if provider.Type == "inline" {
			serveRulesetResult(w, r, req, previewSource{rows: provider.Payload, name: name, origin: "inline", format: "inline"}, export)
			return
		}
		if provider.ExplicitFormat {
			formatHint = provider.Format
		}
		binding = provider.Path
		if provider.Type == "file" {
			if r.Context().Err() != nil {
				return
			}
			b, err := s.readConfiguredRuleCache(provider.Path)
			if r.Context().Err() != nil {
				return
			}
			if err != nil {
				writeError(w, http.StatusNotFound, "Rule-provider source is not available")
				return
			}
			data = b
			source = "local"
			declaredMRS = (provider.ExplicitFormat && strings.EqualFold(provider.Format, "mrs")) || hasMRSSuffix(provider.Path)
		} else {
			rawURL = provider.URL
			binding = rawURL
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
		binding = rawURL
		formatHint = item.Format
		declaredMRS = strings.EqualFold(item.Format, "mrs") || hasMRSSuffix(item.Path)
	}

	if source == "" {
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

	serveRulesetResult(w, r, req, previewSource{
		data: data, name: name, origin: source, binding: binding,
		format: strings.ToLower(formatHint), declaredMRS: declaredMRS,
	}, export)
}

// A request keeps the same published provider identity through fetch and output.
func (s *Server) previewRuleProvider(name string) (*config.RuleProviderEntry, error) {
	snap, err := s.readSnapshot()
	if err != nil {
		return nil, err
	}
	for _, p := range snap.providers {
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
