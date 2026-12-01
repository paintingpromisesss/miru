package server

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"miru/internal/mrs"
)

type RulePreviewResponse struct {
	Name   string   `json:"name"`
	Source string   `json:"source"` // "local" or "remote"
	Type   string   `json:"type"`   // "domain", "ipcidr", "classical"
	Count  int      `json:"count"`
	Rules  []string `json:"rules"`
}

func (s *Server) handleRulePreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "GET only")
		return
	}

	name := strings.TrimSpace(r.URL.Query().Get("name"))
	rawURL := strings.TrimSpace(r.URL.Query().Get("url"))

	if name != "" && !validRuleName(name) {
		writeError(w, http.StatusBadRequest, "Invalid rule name")
		return
	}
	var data []byte
	var source string
	var declaredMRS, providerMRS bool
	var providerPath, providerURL string

	if name != "" {
		for _, p := range s.editor.GetRuleProviders() {
			if p.Name == name {
				configuredPath := p.Path
				providerPath, providerURL = p.Path, p.URL
				providerMRS = p.ExplicitFormat && strings.EqualFold(p.Format, "mrs")
				fullPath, pathErr := s.safeRulePath(configuredPath)
				if b, err := readPreviewFile(fullPath, pathErr); err == nil && len(b) > 0 {
					data = b
					source = "local"
					declaredMRS = providerMRS || hasMRSSuffix(fullPath)
				} else if rawURL == "" && p.URL != "" {
					rawURL = p.URL
				}
				break
			}
		}

		if len(data) == 0 {
			for _, ext := range []string{".mrs", ".yaml", ".txt", ""} {
				candidate := filepath.Join(s.rulesDir, name+ext)
				if b, err := s.readSafePreview(candidate); err == nil && len(b) > 0 {
					data = b
					source = "local"
					declaredMRS = hasMRSSuffix(candidate) || (providerMRS && providerPath == "")
					break
				}
			}
		}

		if len(data) == 0 && rawURL != "" {
			urlBase := filepath.Base(strings.Split(rawURL, "?")[0])
			if urlBase != "" && urlBase != "." && urlBase != "/" {
				candidate := filepath.Join(s.rulesDir, urlBase)
				if b, err := s.readSafePreview(candidate); err == nil && len(b) > 0 {
					data = b
					source = "local"
					declaredMRS = hasMRSSuffix(candidate) || (providerMRS && rawURL == providerURL)
				}
			}
		}
	}

	if len(data) == 0 {
		if rawURL == "" {
			writeError(w, http.StatusNotFound, fmt.Sprintf("Rule %q not found locally and no remote URL provided", name))
			return
		}

		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, rawURL, nil)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("Invalid URL: %v", err))
			return
		}
		req.Header.Set("User-Agent", "Miru/1.0")

		client := publicPreviewClient()
		resp, err := client.Do(req)
		if err != nil {
			writeError(w, http.StatusBadGateway, fmt.Sprintf("Failed to fetch rule from remote: %v", err))
			return
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			writeError(w, http.StatusBadGateway, fmt.Sprintf("Remote server returned HTTP %d", resp.StatusCode))
			return
		}

		b, err := io.ReadAll(io.LimitReader(resp.Body, maxPreviewBytes+1))
		if err != nil {
			writeError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to read remote rule: %v", err))
			return
		}

		if len(b) > maxPreviewBytes {
			writeError(w, http.StatusRequestEntityTooLarge, "Ruleset exceeds preview limit")
			return
		}
		data = b
		source = "remote"
		declaredMRS = hasMRSSuffix(req.URL.Path) || (providerMRS && rawURL == providerURL)
		if resp.Request != nil {
			declaredMRS = declaredMRS || hasMRSSuffix(resp.Request.URL.Path)
		}
	}

	decode := mrs.DecodeAny
	if declaredMRS {
		decode = mrs.DecodeMRS
	}
	decoded, err := decode(data)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("Failed to decode ruleset: %v", err))
		return
	}

	respName := name
	if respName == "" {
		respName = filepath.Base(rawURL)
	}

	writeJSON(w, http.StatusOK, RulePreviewResponse{
		Name:   respName,
		Source: source,
		Type:   string(decoded.Type),
		Count:  len(decoded.Rules),
		Rules:  decoded.Rules,
	})
}

func hasMRSSuffix(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".mrs")
}
