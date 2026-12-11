package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"miru/internal/catalog"
)

type catalogTransportFunc func(*http.Request) (*http.Response, error)

func (f catalogTransportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCatalogSnapshotAndRefresh(t *testing.T) {
	s, mux, _, _ := setupTestServer(t)
	s.catalog = catalog.NewCatalog("fixture/catalog", "main", "", time.Nanosecond, "")
	calls, status := 0, http.StatusOK
	s.catalog.SetTransportForTest(catalogTransportFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if !s.txMu.TryLock() {
			t.Fatal("upstream fetch holds the config transaction lock")
		}
		s.txMu.Unlock()
		body := `{"tree":[{"path":"geosite/fixture.mrs","type":"blob"}]}`
		if status != http.StatusOK {
			body = `{"message":"private upstream fixture"}`
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	}))
	request := func(method, path string, wantStatus int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, path, nil))
		if w.Code != wantStatus {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, wantStatus, w.Body.String())
		}
		return w
	}
	read := func(w *httptest.ResponseRecorder) (int, string, string, bool) {
		t.Helper()
		var body struct {
			Count    int
			LoadedAt string `json:"loaded_at"`
			Warning  string
			Stale    bool
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.Count, body.LoadedAt, body.Warning, body.Stale
	}
	if count, loaded, _, _ := read(request("GET", "/api/catalog", 200)); count != 0 || loaded != "" {
		t.Fatalf("cold snapshot: count=%d loaded_at=%q", count, loaded)
	}
	if w := request("HEAD", "/api/catalog", 200); w.Body.Len() != 0 {
		t.Fatal("HEAD sent a body")
	}
	request("GET", "/api/catalog?action=refresh", 400)
	request("HEAD", "/api/catalog?refresh=true", 400)
	request("GET", "/api/catalog/refresh", 405)
	request("POST", "/api/catalog", 405)
	if calls != 0 {
		t.Fatalf("cold reads or unsupported methods contacted upstream: %d", calls)
	}
	status = http.StatusServiceUnavailable
	if body := request("POST", "/api/catalog/refresh", 502).Body.String(); strings.Contains(body, "private upstream fixture") {
		t.Fatal("response exposes upstream error text")
	}
	status = http.StatusOK
	count, loaded, warning, _ := read(request("POST", "/api/catalog/refresh?source=default", 200))
	if calls != 2 || count != 1 || loaded == "" || warning != "" {
		t.Fatalf("refresh: calls=%d count=%d loaded_at=%q warning=%q", calls, count, loaded, warning)
	}
	if count, _, _, stale := read(request("GET", "/api/catalog", 200)); count != 1 || !stale || calls != 2 {
		t.Fatalf("stale snapshot: count=%d stale=%v calls=%d", count, stale, calls)
	}
	request("HEAD", "/api/catalog", 200)
	status = http.StatusServiceUnavailable
	if count, after, warning, _ := read(request("POST", "/api/catalog/refresh", 200)); count != 1 || after != loaded || warning != "Catalog refresh failed" || calls != 3 {
		t.Fatalf("failed refresh: count=%d loaded_at=%q warning=%q calls=%d", count, after, warning, calls)
	}
}

func TestCatalogRefreshCancellation(t *testing.T) {
	s, mux, _, _ := setupTestServer(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	called := false
	s.catalog.SetTransportForTest(catalogTransportFunc(func(r *http.Request) (*http.Response, error) {
		called = true
		cancel()
		select {
		case <-r.Context().Done():
			return nil, r.Context().Err()
		default:
			t.Fatal("upstream request missed cancellation")
			return nil, context.Canceled
		}
	}))
	mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, "POST", "/api/catalog/refresh", nil))
	if snapshot := s.catalog.Snapshot(); !called || snapshot.Failed || !snapshot.LoadedAt.IsZero() {
		t.Fatalf("canceled refresh changed snapshot: called=%v snapshot=%+v", called, snapshot)
	}
}
