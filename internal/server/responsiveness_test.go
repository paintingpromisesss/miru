package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"miru/internal/catalog"
)

type channelBlock struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func newChannelBlock() *channelBlock {
	return &channelBlock{started: make(chan struct{}), release: make(chan struct{})}
}

func (b *channelBlock) wait() {
	b.once.Do(func() { close(b.started) })
	<-b.release
}

func (b *channelBlock) unblock() { close(b.release) }

type responseBlockedBody struct {
	ctx    context.Context
	closed chan struct{}
	once   sync.Once
}

func (b *responseBlockedBody) Read([]byte) (int, error) {
	<-b.ctx.Done()
	return 0, b.ctx.Err()
}

func (b *responseBlockedBody) Close() error {
	b.once.Do(func() { close(b.closed) })
	return nil
}

type blockingResponseWriter struct {
	header  http.Header
	code    int
	body    bytes.Buffer
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func newBlockingResponseWriter() *blockingResponseWriter {
	return &blockingResponseWriter{header: make(http.Header), started: make(chan struct{}), release: make(chan struct{})}
}

func (w *blockingResponseWriter) Header() http.Header { return w.header }

func (w *blockingResponseWriter) WriteHeader(code int) { w.code = code }

func (w *blockingResponseWriter) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.started) })
	<-w.release
	return w.body.Write(p)
}

func (w *blockingResponseWriter) unblock() { close(w.release) }

func newStatusController(t *testing.T) *httptest.Server {
	t.Helper()
	controller := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/version" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `{"version":"v1.19.2","meta":true}`)
	}))
	t.Cleanup(controller.Close)
	return controller
}

func requireResponsiveStatus(t *testing.T, mux *http.ServeMux) {
	t.Helper()
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/mihomo/status", nil))
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("/api/mihomo/status did not complete while another operation was blocked")
	}
	var status MihomoStatus
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &status) != nil || !status.Alive || status.Version != "v1.19.2" {
		t.Fatalf("unexpected status response %d: %s", rec.Code, rec.Body.String())
	}
}

func requireConfigLockFree(t *testing.T, s *Server) {
	t.Helper()
	if !s.txMu.TryLock() {
		t.Fatal("operation holds the configuration transaction lock while I/O or a response is blocked")
	}
	s.txMu.Unlock()
}

func TestStatusCompletesWhileCatalogUpstreamBlocked(t *testing.T) {
	s, mux, _, _ := setupTestServer(t)
	s.mihomoAPI = newStatusController(t).URL
	block := newChannelBlock()
	s.catalog.SetTransportForTest(catalogTransportFunc(func(r *http.Request) (*http.Response, error) {
		if r.Context().Err() != nil {
			return nil, r.Context().Err()
		}
		block.wait()
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"tree":[{"path":"geosite/fixture.mrs","type":"blob"}]}`)),
			Header:     make(http.Header),
		}, nil
	}))

	codes := make(chan int, 1)
	go func() {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/catalog/refresh", nil))
		codes <- rec.Code
	}()
	select {
	case <-block.started:
	case <-time.After(2 * time.Second):
		t.Fatal("catalog refresh did not reach the transport")
	}
	requireConfigLockFree(t, s)
	requireResponsiveStatus(t, mux)
	block.unblock()
	if code := <-codes; code != http.StatusOK {
		t.Fatalf("catalog refresh returned %d after unblocking", code)
	}
}

func TestStatusCompletesWhilePreviewUpstreamBlocked(t *testing.T) {
	const configText = `rules:
  - RULE-SET,remote,PROXY
  - MATCH,DIRECT
rule-providers:
  remote:
    type: http
    behavior: domain
    format: text
    url: http://preview.example/rules.txt
    path: ./rules/remote.txt
`
	s, mux, _, _ := newRuleCacheServer(t, configText, "", nil)
	s.mihomoAPI = newStatusController(t).URL
	block := newChannelBlock()
	s.previewClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Context().Err() != nil {
			return nil, r.Context().Err()
		}
		block.wait()
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("+.example.com\n")),
			Header:     make(http.Header),
			Request:    r,
		}, nil
	})}

	codes := make(chan int, 1)
	go func() {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/rules/preview", strings.NewReader(`{"provider":"remote"}`)))
		codes <- rec.Code
	}()
	select {
	case <-block.started:
	case <-time.After(2 * time.Second):
		t.Fatal("preview did not reach the transport")
	}
	requireConfigLockFree(t, s)
	requireResponsiveStatus(t, mux)
	block.unblock()
	if code := <-codes; code != http.StatusOK {
		t.Fatalf("preview returned %d after unblocking", code)
	}
}

func TestStatusCompletesWhileCatalogResponseBlocked(t *testing.T) {
	s, mux, _, _ := setupTestServer(t)
	s.mihomoAPI = newStatusController(t).URL
	s.catalog.SetFilesForTest(nil)

	writer := newBlockingResponseWriter()
	done := make(chan struct{})
	go func() {
		mux.ServeHTTP(writer, httptest.NewRequest(http.MethodGet, "/api/catalog", nil))
		close(done)
	}()
	select {
	case <-writer.started:
	case <-time.After(2 * time.Second):
		t.Fatal("catalog did not reach its response body")
	}
	requireConfigLockFree(t, s)
	requireResponsiveStatus(t, mux)
	writer.unblock()
	<-done
}

func TestStatusCompletesWhilePreviewResponseBlocked(t *testing.T) {
	const configText = `rules:
  - RULE-SET,local,PROXY
  - MATCH,DIRECT
rule-providers:
  local:
    type: file
    behavior: domain
    format: text
    path: ./rules/local.txt
`
	s, mux, _, rulesDir := newRuleCacheServer(t, configText, "", nil)
	s.mihomoAPI = newStatusController(t).URL
	if err := os.WriteFile(filepath.Join(rulesDir, "local.txt"), []byte("+.example.com\n"), 0600); err != nil {
		t.Fatal(err)
	}

	writer := newBlockingResponseWriter()
	done := make(chan struct{})
	go func() {
		mux.ServeHTTP(writer, httptest.NewRequest(http.MethodPost, "/api/rules/preview", strings.NewReader(`{"provider":"local"}`)))
		close(done)
	}()
	select {
	case <-writer.started:
	case <-time.After(2 * time.Second):
		t.Fatal("preview did not reach its response body")
	}
	requireConfigLockFree(t, s)
	requireResponsiveStatus(t, mux)
	writer.unblock()
	<-done
}

func TestPreviewCancellationStopsBlockedBody(t *testing.T) {
	const configText = `rules:
  - RULE-SET,remote,PROXY
  - MATCH,DIRECT
rule-providers:
  remote:
    type: http
    behavior: domain
    format: text
    url: http://preview.example/rules.txt
    path: ./rules/remote.txt
`
	s, mux, _, _ := newRuleCacheServer(t, configText, "", nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{})
	var body *responseBlockedBody
	calls := 0
	s.previewClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		body = &responseBlockedBody{ctx: r.Context(), closed: make(chan struct{})}
		close(started)
		return &http.Response{StatusCode: http.StatusOK, Body: body, Header: make(http.Header), Request: r}, nil
	})}

	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/rules/preview", strings.NewReader(`{"provider":"remote"}`)))
		close(done)
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("preview did not reach the transport")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("preview did not stop after cancellation")
	}
	select {
	case <-body.closed:
	default:
		t.Fatal("canceled preview left the response body open")
	}
	if calls != 1 || rec.Body.Len() != 0 {
		t.Fatalf("canceled preview made %d requests and wrote %q", calls, rec.Body.String())
	}
}

func TestRefreshAndPreviewSkipNikkiMutationPreflight(t *testing.T) {
	const configText = `rules:
  - RULE-SET,remote,PROXY
  - MATCH,DIRECT
rule-providers:
  remote:
    type: http
    behavior: domain
    format: text
    url: http://preview.example/rules.txt
    path: ./rules/remote.txt
`
	// This setting makes every mutation preflight reject before the handler.
	stubNikkiSettings(t, `["yes","1",null]`, true)

	s, mux, configPath, _ := newRuleCacheServer(t, configText, "", nil)
	s.mode = "nikki"
	s.effectivePath = configPath
	s.catalog = catalog.NewCatalog("fixture/catalog", "main", "", time.Hour, "")
	s.catalog.SetTransportForTest(catalogTransportFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"tree":[{"path":"geosite/fixture.mrs","type":"blob"}]}`)),
			Header:     make(http.Header),
		}, nil
	}))
	s.previewClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("+.example.com\n")),
			Header:     make(http.Header),
			Request:    r,
		}, nil
	})}

	for _, tc := range []struct {
		path, body string
	}{
		{"/api/catalog/refresh", ""},
		{"/api/rules/preview", `{"provider":"remote"}`},
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("POST %s entered the mutation preflight: %d: %s", tc.path, rec.Code, rec.Body.String())
		}
	}
}

func TestPreviewCanceledBeforeLocalLookupDoesNotRespond(t *testing.T) {
	const configText = `rules:
  - RULE-SET,local,PROXY
  - MATCH,DIRECT
rule-providers:
  local:
    type: file
    behavior: domain
    format: text
    path: ./rules/local.txt
`
	_, mux, _, rulesDir := newRuleCacheServer(t, configText, "", nil)
	if err := os.WriteFile(filepath.Join(rulesDir, "local.txt"), []byte("+.example.com\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/rules/preview", strings.NewReader(`{"provider":"local"}`)))
	if rec.Body.Len() != 0 {
		t.Fatalf("canceled local preview wrote a response: %s", rec.Body.String())
	}
}
