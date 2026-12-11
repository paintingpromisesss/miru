package server

import (
	"encoding/json"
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
)

func TestPreviewIdentityContract(t *testing.T) {
	const configText = `rules:
  - RULE-SET,local,PROXY
  - MATCH,DIRECT
rule-providers:
  local:
    type: file
    behavior: domain
    format: text
    path: ./rules/local.txt
  remote:
    type: http
    behavior: domain
    format: text
    url: https://remote.example/remote.txt
    path: ./rules/remote.txt
`
	srv, mux, cfgPath, rulesDir := newRuleCacheServer(t, configText, "", func() error { return nil })
	for name, body := range map[string]string{
		"local.txt":        "+.local.example\n",
		"remote.txt":       "+.cached.example\n",
		"spotify.txt":      "+.unrelated-local.example\n",
		"spotify-flat.txt": "+.other-local.example\n",
	} {
		if err := os.WriteFile(filepath.Join(rulesDir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}

	srv.catalog = catalog.NewCatalog("fixture/first", "main", "", time.Hour, "")
	srv.catalog.SetFilesForTest([]catalog.GitHubFile{{
		Name: "spotify", Path: "spotify.txt", Category: "fixture", Behavior: "domain", Format: "text",
		URL: "https://one.example/spotify.txt",
	}})
	second := catalog.NewCatalog("fixture/second", "main", "", time.Hour, "")
	second.SetFilesForTest([]catalog.GitHubFile{{
		Name: "spotify", Path: "spotify-flat.txt", Category: "fixture", Behavior: "domain", Format: "text",
		URL: "https://two.example/spotify.txt",
	}})
	srv.catalogs = map[string]*catalog.Catalog{"second": second}
	badMRS := catalog.NewCatalog("fixture/badmrs", "main", "", time.Hour, "")
	badMRS.SetFilesForTest([]catalog.GitHubFile{{
		Name: "broken", Path: "broken.mrs", Category: "fixture", Behavior: "domain", Format: "mrs",
		URL: "https://mrs.example/broken.mrs",
	}})
	srv.catalogs["badmrs"] = badMRS

	var calls atomic.Int32
	srv.previewClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		body := map[string]string{
			"one.example":    "+.one-source.example\n",
			"two.example":    "+.two-source.example\n",
			"remote.example": "+.remote-source.example\n",
			"mrs.example":    "MRS",
		}[r.URL.Host]
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(body)),
			Header:     make(http.Header),
			Request:    r,
		}, nil
	})}

	list := func(source string) (string, *CatalogItemResponse) {
		t.Helper()
		path := "/api/catalog"
		if source != "" {
			path += "?source=" + source
		}
		rec := requestJSON(t, mux, http.MethodGet, path, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s returned %d: %s", path, rec.Code, rec.Body.String())
		}
		var body struct {
			CatalogID string `json:"catalog_id"`
			Items     []CatalogItemResponse
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.CatalogID == "" || len(body.Items) != 1 || body.Items[0].ID == "" {
			t.Fatalf("catalog did not publish scoped ids: %+v", body)
		}
		return body.CatalogID, &body.Items[0]
	}
	preview := func(payload string) *httptestResponse {
		t.Helper()
		rec := requestJSON(t, mux, http.MethodPost, "/api/rules/preview", []byte(payload))
		var body RulePreviewResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return &httptestResponse{rec, body}
	}

	firstID, firstItem := list("default")
	secondID, secondItem := list("second")
	if firstID == secondID || firstItem.ID == secondItem.ID || firstItem.Name != secondItem.Name {
		t.Fatalf("catalog ids are not distinct: %s/%s vs %s/%s", firstID, firstItem.ID, secondID, secondItem.ID)
	}
	if got := preview(`{"catalog":"` + firstID + `","item":"` + firstItem.ID + `"}`); got.Code != http.StatusOK || got.Body.Source != "remote" || !slicesEqual(got.Body.Rules, "+.one-source.example") {
		t.Fatalf("first catalog preview = %d %+v", got.Code, got.Body)
	}
	if got := preview(`{"catalog":"` + secondID + `","item":"` + secondItem.ID + `"}`); got.Code != http.StatusOK || got.Body.Source != "remote" || !slicesEqual(got.Body.Rules, "+.two-source.example") {
		t.Fatalf("second catalog preview = %d %+v", got.Code, got.Body)
	}
	if calls.Load() != 2 {
		t.Fatalf("catalog previews made %d network calls", calls.Load())
	}

	if got := preview(`{"provider":"local"}`); got.Code != http.StatusOK || got.Body.Source != "local" || !slicesEqual(got.Body.Rules, "+.local.example") {
		t.Fatalf("file provider preview = %d %+v", got.Code, got.Body)
	}
	if calls.Load() != 2 {
		t.Fatalf("file provider preview made network calls: %d", calls.Load())
	}
	if got := preview(`{"provider":"remote"}`); got.Code != http.StatusOK || got.Body.Source != "remote" || !slicesEqual(got.Body.Rules, "+.remote-source.example") {
		t.Fatalf("HTTP provider preview = %d %+v", got.Code, got.Body)
	}
	if calls.Load() != 3 {
		t.Fatalf("HTTP provider preview did not use the selected remote source: %d", calls.Load())
	}
	badID, badItem := list("badmrs")
	if got := preview(`{"catalog":"` + badID + `","item":"` + badItem.ID + `"}`); got.Code != http.StatusUnprocessableEntity || got.Body.Rules != nil {
		t.Fatalf("declared MRS catalog item returned %d: %+v", got.Code, got.Body)
	}
	if calls.Load() != 4 {
		t.Fatalf("MRS catalog preview did not fetch the selected source: %d", calls.Load())
	}

	second.SetFilesForTest([]catalog.GitHubFile{{
		Name: "spotify", Path: "spotify-flat.txt", Category: "fixture", Behavior: "domain", Format: "text",
		URL: "https://two.example/spotify.txt",
	}})
	if got := preview(`{"catalog":"` + secondID + `","item":"` + secondItem.ID + `"}`); got.Code != http.StatusConflict {
		t.Fatalf("stale item returned %d: %+v", got.Code, got.Body)
	}
	_, freshItem := list("second")
	generation, _, _ := strings.Cut(freshItem.ID, ".")
	if got := preview(`{"catalog":"` + secondID + `","item":"` + generation + `.deadbeef"}`); got.Code != http.StatusNotFound {
		t.Fatalf("unknown item returned %d: %+v", got.Code, got.Body)
	}
	if got := preview(`{"provider":"missing"}`); got.Code != http.StatusNotFound {
		t.Fatalf("unknown provider returned %d: %+v", got.Code, got.Body)
	}

	for _, payload := range []string{
		`{"catalog":"` + firstID + `","item":"` + firstItem.ID + `","provider":"local"}`,
		`{"catalog":"` + firstID + `"}`,
		`{"item":"` + firstItem.ID + `"}`,
		`{"url":"https://one.example/spotify.txt"}`,
		`{"provider":"local","path":"./rules/local.txt"}`,
	} {
		if got := preview(payload); got.Code != http.StatusBadRequest {
			t.Fatalf("mixed selector %s returned %d: %+v", payload, got.Code, got.Body)
		}
	}
	getCalls := calls.Load()
	legacy := requestJSON(t, mux, http.MethodGet, "/api/rules/preview?name=remote&url=https://remote.example/remote.txt", nil)
	if legacy.Code != http.StatusMethodNotAllowed || calls.Load() != getCalls {
		t.Fatalf("legacy GET did work: %d, calls %d -> %d", legacy.Code, getCalls, calls.Load())
	}

	preset := `{"name":"preset","catalog":"` + secondID + `","item":"` + freshItem.ID + `","proxy_group":"PROXY"}`
	if rec := requestJSON(t, mux, http.MethodPost, "/api/rules", []byte(preset)); rec.Code != http.StatusOK {
		t.Fatalf("catalog preset add returned %d: %s", rec.Code, rec.Body.String())
	}
	saved, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(saved), "https://two.example/spotify.txt") || strings.Contains(string(saved), "https://one.example/spotify.txt") {
		t.Fatalf("catalog preset did not use the selected source:\n%s", saved)
	}
}

type httptestResponse struct {
	*httptest.ResponseRecorder
	Body RulePreviewResponse
}

func slicesEqual(got []string, want string) bool {
	return len(got) == 1 && got[0] == want
}
