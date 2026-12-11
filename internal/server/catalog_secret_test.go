package server

import (
	"net/http"
	"strings"
	"testing"

	"miru/internal/catalog"
)

func TestCatalogReadDropsSourceCredentials(t *testing.T) {
	srv, mux, _, _ := setupTestServer(t)
	srv.catalog.SetFilesForTest([]catalog.GitHubFile{{
		Name: "fixture", Path: "fixture.mrs", Category: "geosite", Behavior: "domain", Format: "mrs",
		URL: "https://catalog-user:catalog-secret@example.com/fixture.mrs?token=catalog-query-secret#fragment",
	}})

	rec := requestJSON(t, mux, http.MethodGet, "/api/catalog", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/catalog returned %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, secret := range []string{"catalog-user", "catalog-secret", "catalog-query-secret", "fragment"} {
		if strings.Contains(body, secret) {
			t.Fatalf("catalog response exposed %q: %s", secret, body)
		}
	}
	if !strings.Contains(body, `"url":"https://example.com/fixture.mrs"`) {
		t.Fatalf("catalog response lost its public source path: %s", body)
	}
}
