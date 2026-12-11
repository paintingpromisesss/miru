package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"

	"miru/internal/config"
)

// registerCurrentClientRoutes models the previously loaded view for legacy
// behavior tests. Revision-specific tests exercise the unwrapped API instead.
func registerCurrentClientRoutes(s *Server, mux *http.ServeMux) {
	inner := http.NewServeMux()
	s.RegisterRoutes(inner)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodDelete {
			switch r.URL.Path {
			case "/api/rules", "/api/proxy-groups", "/api/proxy-providers", "/api/raw-rules", "/api/raw-rules/move", "/api/domains", "/api/quic/global":
				if source, err := os.ReadFile(s.configPath); err == nil && r.Header.Get("If-Match") == "" {
					r.Header.Set("If-Match", revisionToken(sha256.Sum256(source)))
				}
				setTestExpectedRule(s, r)
			}
		}
		inner.ServeHTTP(w, r)
	})
}

func setTestExpectedRule(s *Server, r *http.Request) {
	if len(r.Header.Values(expectedRuleHeader)) != 0 {
		return
	}
	index := -1
	switch {
	case r.Method == http.MethodDelete && r.URL.Path == "/api/raw-rules":
		i, err := strconv.Atoi(r.URL.Query().Get("index"))
		if err != nil {
			return
		}
		index = i
	case r.Method == http.MethodPut && (r.URL.Path == "/api/raw-rules" || r.URL.Path == "/api/rules"), r.URL.Path == "/api/raw-rules/move" && r.Method == http.MethodPost:
		if r.Body == nil || r.Body == http.NoBody {
			return
		}
		data, err := io.ReadAll(r.Body)
		_ = r.Body.Close()
		r.Body = io.NopCloser(bytes.NewReader(data))
		if err != nil {
			return
		}
		var input struct {
			Index *int `json:"index"`
			From  *int `json:"from"`
		}
		if json.Unmarshal(data, &input) != nil {
			return
		}
		if input.Index != nil {
			index = *input.Index
		}
		if input.From != nil {
			index = *input.From
		}
	default:
		return
	}
	if index < 0 {
		return
	}
	editor, err := config.NewModeEditor(s.configPath, s.mode)
	if err != nil {
		return
	}
	rules, _ := editor.RulesForPositions()
	if index < len(rules) {
		r.Header.Set(expectedRuleHeader, url.PathEscape(rules[index]))
	} else if index == len(rules) {
		r.Header.Set(expectedRuleHeader, "")
	}
}
