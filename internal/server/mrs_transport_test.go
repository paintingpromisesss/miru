package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"miru/internal/catalog"
)

const transportRoute = "/api/rules/preview/mrs"
const transportConfig = `
rules: [MATCH,DIRECT]
rule-providers:
  file: {type: file, behavior: domain, format: mrs, path: ./rules/list.mrs}
  text: {type: file, behavior: domain, format: text, path: ./rules/text.list}
  yaml: {type: file, behavior: domain, format: yaml, path: ./rules/list.yaml}
  inline: {type: inline, behavior: classical, payload: ["DOMAIN,example.org"]}
  empty: {type: file, behavior: domain, format: mrs, path: ./rules/empty.mrs}
  ambiguous: {type: file, behavior: domain, path: ./rules/no-extension}
  remote-text: {type: http, behavior: domain, format: text, url: "https://assets.example/plain.list"}
  remote: {type: http, behavior: ipcidr, format: mrs, path: ./rules/cache.mrs, url: "https://assets.example/list?token=redactme"}
  private: {type: http, behavior: domain, format: mrs, path: ./rules/private.mrs, url: "https://127.0.0.1/private.mrs"}
`

func transportFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "mrs", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestMRSTransportExactLocalAndFallback(t *testing.T) {
	_, mux, _, dir := newRuleCacheServer(t, transportConfig, "", nil)
	want := transportFixture(t, "memory/domains-73000.mrs")
	for name, data := range map[string][]byte{"list.mrs": want, "no-extension": want, "text.list": []byte("+.example.org\n"), "list.yaml": []byte("payload: []\n"), "empty.mrs": []byte("broken fixture")} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"file", "ambiguous"} {
		got := requestJSON(t, mux, "POST", transportRoute, []byte(`{"provider":"`+name+`"}`))
		if got.Code != 200 || !bytes.Equal(got.Body.Bytes(), want) {
			t.Fatalf("%s status %d, received %d bytes; want unchanged %d-byte MRS", name, got.Code, got.Body.Len(), len(want))
		}
		h := got.Header()
		if h.Get("Content-Type") != "application/octet-stream" || h.Get("X-Miru-MRS-Source") != "local" || h.Get("Content-Length") != strconv.Itoa(len(want)) || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment;") || h.Get("Cache-Control") != "no-store" || h.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("incorrect attachment headers: %v", h)
		}
	}
	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{"provider":"text"}`, 415}, {`{"provider":"yaml"}`, 415}, {`{"provider":"inline"}`, 415}, {`{"provider":"empty"}`, 422},
		{`{"provider":"missing"}`, 404}, {`{"provider":"file","url":"https://assets.example"}`, 400}, {`{"path":"list.mrs"}`, 400},
		{`{"provider":"file","catalog":"x","item":"y"}`, 400}, {`{"catalog":"x"}`, 400}, {`{"provider":"file","source":"remote"}`, 400},
		{`{"provider":"remote","source":"wrong"}`, 400}, {`{"provider":"remote","source":"file"}`, 404}, {`{"provider":"private"}`, 400},
	} {
		got := requestJSON(t, mux, "POST", transportRoute, []byte(tc.body))
		if got.Code != tc.status {
			t.Errorf("%s -> %d %s, want %d", tc.body, got.Code, got.Body, tc.status)
		}
	}
	if got := requestJSON(t, mux, "GET", transportRoute, nil); got.Code != 405 {
		t.Errorf("GET -> %d", got.Code)
	}
}

func TestMRSTransportRemoteAndExplicitCache(t *testing.T) {
	srv, mux, _, dir := newRuleCacheServer(t, transportConfig, "", nil)
	local, remote := transportFixture(t, "domain.mrs"), transportFixture(t, "ipcidr.mrs")
	if err := os.WriteFile(filepath.Join(dir, "cache.mrs"), local, 0600); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	srv.previewClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		if r.URL.Host != "assets.example" || r.URL.Query().Get("token") != "redactme" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Fatal("upstream request source/auth changed")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(remote)), ContentLength: int64(len(remote)), Header: make(http.Header), Request: r}, nil
	})}
	for _, tc := range []struct {
		json   string
		data   []byte
		source string
		calls  int32
	}{
		{`{"provider":"remote","source":"file"}`, local, "local", 0}, {`{"provider":"remote"}`, remote, "remote", 1}, {`{"provider":"remote","source":"remote"}`, remote, "remote", 2},
	} {
		req := httptest.NewRequest("POST", transportRoute, strings.NewReader(tc.json))
		req.SetBasicAuth("miru", "fixture")
		req.Header.Set("Cookie", "fixture=private")
		result := httptest.NewRecorder()
		mux.ServeHTTP(result, req)
		if result.Code != 200 || !bytes.Equal(result.Body.Bytes(), tc.data) || result.Header().Get("X-Miru-MRS-Source") != tc.source || calls.Load() != tc.calls || strings.Contains(fmt.Sprint(result.Header()), "redactme") {
			t.Fatalf("%s status %d, wrong source/bytes/contact/headers", tc.json, result.Code)
		}
	}
}

func TestMRSTransportCatalogVersionAndSlot(t *testing.T) {
	srv, mux, _, _ := newRuleCacheServer(t, transportConfig, "", nil)
	cat := catalog.NewCatalog("fixture/list", "main", "", time.Hour, "")
	files := []catalog.GitHubFile{{Name: "item", Path: "item.mrs", Category: "fixture", Behavior: "domain", Format: "mrs", URL: "https://selected.example/item.mrs"}}
	cat.SetFilesForTest(files)
	srv.catalog = cat
	list := requestJSON(t, mux, "GET", "/api/catalog", nil)
	var current struct {
		CatalogID string `json:"catalog_id"`
		Items     []CatalogItemResponse
	}
	if err := json.Unmarshal(list.Body.Bytes(), &current); err != nil || len(current.Items) != 1 {
		t.Fatalf("catalog fixture: %v", err)
	}
	selector := []byte(fmt.Sprintf(`{"catalog":%q,"item":%q}`, current.CatalogID, current.Items[0].ID))
	want := transportFixture(t, "domain.mrs")
	var calls atomic.Int32
	srv.previewClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(want)), ContentLength: int64(len(want)), Header: make(http.Header), Request: r}, nil
	})}
	srv.previewSlots <- struct{}{}
	srv.previewSlots <- struct{}{}
	got := requestJSON(t, mux, "POST", transportRoute, selector)
	if got.Code != 429 || calls.Load() != 0 {
		t.Fatalf("slot: %d / %d calls", got.Code, calls.Load())
	}
	<-srv.previewSlots
	<-srv.previewSlots
	got = requestJSON(t, mux, "POST", transportRoute, selector)
	if got.Code != 200 || !bytes.Equal(got.Body.Bytes(), want) || calls.Load() != 1 {
		t.Fatalf("catalog result: %d / %d calls", got.Code, calls.Load())
	}
	cat.SetFilesForTest(files)
	got = requestJSON(t, mux, "POST", transportRoute, selector)
	if got.Code != 409 || calls.Load() != 1 {
		t.Fatalf("stale catalog: %d / %d calls", got.Code, calls.Load())
	}
}

// Real HTTP matters: after headers commit, an error response must interrupt the
// transport, not turn the bytes already sent into a successful smaller file.
func TestMRSTransportRejectsIncompleteResponse(t *testing.T) {
	const capBytes = 16 << 20
	fixture := transportFixture(t, "domain.mrs")
	for _, tc := range []struct {
		name         string
		size, length int64
		wantStatus   int
		broken       bool
	}{
		{"chunk error at cap", capBytes, -1, 200, true},
		{"known oversize", 4, capBytes + 1, 413, false}, {"chunked exact cap", capBytes, -1, 200, false},
		{"chunked too long", capBytes + 1, -1, 200, true}, {"truncated declared length", 1 << 16, 2 << 16, 200, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, mux, _, _ := newRuleCacheServer(t, transportConfig, "", nil)
			// These are transport fixtures; validity of the MRS payload is owned by the browser.
			raw := io.MultiReader(bytes.NewReader(fixture[:4]), io.LimitReader(zeroTransportReader{}, tc.size-4))
			if tc.name == "chunk error at cap" {
				raw = io.MultiReader(raw, badTransportEnd{})
			}
			srv.previewClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				resp := &http.Response{StatusCode: 200, Body: io.NopCloser(raw), ContentLength: tc.length, Header: make(http.Header), Request: r, ProtoMajor: 1, ProtoMinor: 1}
				if tc.length < 0 {
					resp.TransferEncoding = []string{"chunked"}
				}
				return resp, nil
			})}
			h := httptest.NewServer(mux)
			defer h.Close()
			res, err := h.Client().Post(h.URL+transportRoute, "application/json", strings.NewReader(`{"provider":"remote"}`))
			if err != nil {
				if tc.broken {
					return
				}
				t.Fatal(err)
			}
			defer res.Body.Close()
			n, err := io.Copy(io.Discard, res.Body)
			if res.StatusCode != tc.wantStatus || tc.broken != (err != nil) || (tc.wantStatus == 200 && !tc.broken && n != tc.size) || n > capBytes {
				t.Fatalf("status %d bytes %d error %v", res.StatusCode, n, err)
			}
		})
	}
}

type zeroTransportReader struct{}

func (zeroTransportReader) Read(b []byte) (int, error) { clear(b); return len(b), nil }

func TestMRSTransportCancellationAndRoot(t *testing.T) {
	srv, mux, _, dir := newRuleCacheServer(t, transportConfig, "", nil)
	other := filepath.Join(t.TempDir(), "other.mrs")
	if err := os.WriteFile(other, transportFixture(t, "domain.mrs"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(dir, "list.mrs")); err != nil {
		t.Fatal(err)
	}
	got := requestJSON(t, mux, "POST", transportRoute, []byte(`{"provider":"file"}`))
	if got.Code != 404 || got.Header().Get("X-Miru-MRS-Source") != "" {
		t.Fatalf("file root %d", got.Code)
	}
	var calls atomic.Int32
	srv.previewClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { calls.Add(1); return nil, fmt.Errorf("unexpected") })}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequestWithContext(ctx, "POST", transportRoute, strings.NewReader(`{"provider":"remote"}`))
	mux.ServeHTTP(httptest.NewRecorder(), req)
	if calls.Load() != 0 {
		t.Fatal("canceled request started a remote read")
	}
}

type badTransportEnd struct{}

func (badTransportEnd) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestMRSTransportStreamsBeforeUpstreamFinishes(t *testing.T) {
	srv, mux, _, _ := newRuleCacheServer(t, transportConfig, "", nil)
	fixture := transportFixture(t, "domain.mrs")
	// Pad the source beyond the net/http writer buffer; this tests transport,
	// not whether the client considers this mock source a valid decoded bundle.
	first := append(append([]byte(nil), fixture...), make([]byte, 64<<10)...)
	rest := []byte("last bytes")
	pr, pw := io.Pipe()
	defer pr.Close()
	defer pw.Close()
	release := make(chan struct{})
	var unblockOnce sync.Once
	unblock := func() { unblockOnce.Do(func() { close(release) }) }
	go func() { _, _ = pw.Write(first); <-release; _, _ = pw.Write(rest); _ = pw.Close() }()
	srv.previewClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: pr, ContentLength: int64(len(first) + len(rest)), Request: r, Header: make(http.Header)}, nil
	})}
	live := httptest.NewServer(mux)
	defer live.Close()
	defer unblock()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req := httptest.NewRequestWithContext(ctx, "POST", transportRoute, strings.NewReader(`{"provider":"remote"}`))
	// An ordinary client request can receive bytes before the producer completes.
	req.URL.Scheme = "http"
	req.URL.Host = live.Listener.Addr().String()
	req.RequestURI = ""
	response, err := live.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var head [4]byte
	if _, err = io.ReadFull(response.Body, head[:]); err != nil || !bytes.Equal(head[:], fixture[:4]) {
		t.Fatalf("early bytes %x: %v", head, err)
	}
	unblock()
	got, err := io.ReadAll(response.Body)
	if err != nil || !bytes.Equal(got, append(first[4:], rest...)) {
		t.Fatalf("body after release: %d bytes, %v", len(got), err)
	}
}

func TestMRSTransportUpstreamErrorsAreNotTextFallback(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		encoding string
		size     int64
		raw      string
	}{
		{"upstream unavailable", 503, "", 4, "text"}, {"content coding", 200, "gzip", 4, "text"}, {"unframed HTTP", 200, "", -1, "text"}, {"short source", 200, "", 6, "te"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, mux, _, _ := newRuleCacheServer(t, transportConfig, "", nil)
			srv.previewClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				h := make(http.Header)
				if tc.encoding != "" {
					h.Set("Content-Encoding", tc.encoding)
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.raw)), ContentLength: tc.size, ProtoMajor: 1, ProtoMinor: 1, Header: h, Request: r}, nil
			})}
			for _, provider := range []string{"remote", "remote-text"} {
				got := requestJSON(t, mux, "POST", transportRoute, []byte(`{"provider":"`+provider+`"}`))
				if got.Code != 502 || got.Header().Get("X-Miru-MRS-Source") != "" || strings.Contains(got.Body.String(), "redactme") {
					t.Fatalf("wrong/error-disclosing status %d: %s", got.Code, got.Body)
				}
				gotFraming := strings.Contains(got.Body.String(), "raw_framing_unsupported")
				if want := provider == "remote-text" && (tc.name == "content coding" || tc.name == "unframed HTTP"); gotFraming != want {
					t.Fatalf("incorrect guarded-fallback signal: %s", got.Body)
				}
			}
		})
	}
}

// A mutable source may switch formats between the raw probe and the browser's
// text fallback. Neither the page nor the export may then decode MRS on the router.
func TestBrowserFallbackCannotSwitchToServerMRS(t *testing.T) {
	_, mux, _, dir := newRuleCacheServer(t, transportConfig, "", nil)
	path := filepath.Join(dir, "no-extension")
	if err := os.WriteFile(path, []byte("example.org\n"), 0600); err != nil {
		t.Fatal(err)
	}
	payload := []byte(`{"provider":"ambiguous"}`)
	if got := requestJSON(t, mux, "POST", transportRoute, payload); got.Code != 415 {
		t.Fatalf("text probe %d", got.Code)
	}
	legacy := func(route string, guard bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", route, bytes.NewReader(payload))
		if guard {
			req.Header.Set("X-Miru-Preview-Client", "no-mrs")
		}
		got := httptest.NewRecorder()
		mux.ServeHTTP(got, req)
		return got
	}
	if got := legacy("/api/rules/preview", true); got.Code != 200 {
		t.Fatalf("guard blocked text: %d", got.Code)
	}
	for _, data := range [][]byte{transportFixture(t, "domain.mrs"), {'M', 'R', 'S', 1}} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		for _, route := range []string{"/api/rules/preview", "/api/rules/preview/export"} {
			got := legacy(route, true)
			if got.Code != 409 || !strings.Contains(got.Body.String(), "source_changed") || got.Header().Get("Content-Disposition") != "" {
				t.Fatalf("%s switched formats: %d %s", route, got.Code, got.Body)
			}
		}
	}
	if err := os.WriteFile(path, transportFixture(t, "domain.mrs"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := legacy("/api/rules/preview", false); got.Code != 200 {
		t.Fatalf("legacy compatibility: %d", got.Code)
	}
}
