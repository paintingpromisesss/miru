package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"miru/internal/catalog"
	"miru/internal/config"
	"miru/internal/server"
)

type routeTransport func(*http.Request) (*http.Response, error)

func (f routeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAdminPolicyOnCatalogRefreshAndPreview(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")
	const configText = "rules:\n  - MATCH,DIRECT\nrule-providers: {}\n"
	if err := os.WriteFile(configPath, []byte(configText), 0600); err != nil {
		t.Fatal(err)
	}
	editor, err := config.NewYAMLEditor(configPath)
	if err != nil {
		t.Fatal(err)
	}
	cat := catalog.NewCatalog("fixture/catalog", "main", "", time.Hour, "")
	var upstreamCalls atomic.Int32
	cat.SetTransportForTest(routeTransport(func(*http.Request) (*http.Response, error) {
		upstreamCalls.Add(1)
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"tree":[{"path":"geosite/fixture.mrs","type":"blob"}]}`)),
			Header:     make(http.Header),
		}, nil
	}))
	srv := server.New(server.Config{
		Editor: editor, Catalog: cat, RulesDir: filepath.Join(dir, "rules"), ConfigPath: configPath,
		Mode: "standalone", Apply: func() error { return nil },
	})
	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)
	access, err := newAdminAccess("127.0.0.1", "8787", "fixture", false, false, "")
	if err != nil {
		t.Fatal(err)
	}
	handler := access.wrap(mux, "fixture")

	for _, tc := range []struct {
		name, method, path, origin, password string
		wantStatus                           int
		wantCalls                            int32
	}{
		{"raw MRS without password", http.MethodPost, "/api/rules/preview/mrs", "", "", http.StatusUnauthorized, 0},
		{"raw MRS without origin", http.MethodPost, "/api/rules/preview/mrs", "", "fixture", http.StatusForbidden, 0},
		{"raw MRS with foreign origin", http.MethodPost, "/api/rules/preview/mrs", "http://other.invalid", "fixture", http.StatusForbidden, 0},
		{"raw MRS with trusted origin and no selector", http.MethodPost, "/api/rules/preview/mrs", "http://127.0.0.1:8787", "fixture", http.StatusBadRequest, 0},
		{"provider update unauthenticated", http.MethodPost, "/api/providers/refresh", "", "", http.StatusUnauthorized, 0},
		{"provider update without origin", http.MethodPost, "/api/providers/refresh", "", "fixture", http.StatusForbidden, 0},
		{"provider update with foreign origin", http.MethodPost, "/api/providers/refresh", "http://other.invalid", "fixture", http.StatusForbidden, 0},
		{"provider update with trusted origin and no selector", http.MethodPost, "/api/providers/refresh", "http://127.0.0.1:8787", "fixture", http.StatusBadRequest, 0},
		{"refresh unauthenticated", http.MethodPost, "/api/catalog/refresh", "", "", http.StatusUnauthorized, 0},
		{"refresh without origin", http.MethodPost, "/api/catalog/refresh", "", "fixture", http.StatusForbidden, 0},
		{"refresh with trusted origin", http.MethodPost, "/api/catalog/refresh", "http://127.0.0.1:8787", "fixture", http.StatusOK, 1},
		{"preview without origin", http.MethodPost, "/api/rules/preview", "", "fixture", http.StatusForbidden, 1},
		{"preview with trusted origin", http.MethodPost, "/api/rules/preview", "http://127.0.0.1:8787", "fixture", http.StatusNotFound, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := ""
			if tc.path == "/api/rules/preview" {
				body = `{"provider":"missing"}`
			}
			var r *http.Request
			if body == "" {
				r = httptest.NewRequestWithContext(context.Background(), tc.method, tc.path, nil)
			} else {
				r = httptest.NewRequestWithContext(context.Background(), tc.method, tc.path, strings.NewReader(body))
			}
			r.Host = "127.0.0.1:8787"
			if tc.password != "" {
				r.SetBasicAuth("miru", tc.password)
			}
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != tc.wantStatus || upstreamCalls.Load() != tc.wantCalls {
				t.Fatalf("got status %d and %d catalog calls, want %d and %d: %s", w.Code, upstreamCalls.Load(), tc.wantStatus, tc.wantCalls, w.Body.String())
			}
		})
	}
}
