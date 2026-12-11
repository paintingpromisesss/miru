package server

import (
	"context"
	"io"
	"miru/internal/catalog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Exercise registered routes, not only the parser helpers. A rejected body must
// have no effects, even with no Content-Length (e.g. chunked input).
func TestAPIBodyBoundaries(t *testing.T) {
	_, mux, path, _ := setupTestServer(t)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path, body string
		want       int
	}{
		{"/api/raw-rules", `{"rule":"DOMAIN,a.example,DIRECT"} {"x":1}`, 400},
		{"/api/quic/global", `{"enabled":true}` + "!", 400},
		{"/api/rules/preview", `{"provider":"missing"}` + strings.Repeat(" ", 1<<20), 413},
		{"/api/raw-rules", `{"rule":"DOMAIN,b.example,DIRECT"}` + strings.Repeat(" ", 1<<20), 413},
		{"/api/reload", strings.Repeat(" ", (1<<20)+1), 413},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body))
		req.ContentLength = -1
		mux.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%s: got %d want %d", tc.path, rec.Code, tc.want)
		}
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Fatalf("invalid requests changed config: %v", err)
	}
}

func TestSnapshotReadDoesNotBlockWrite(t *testing.T) {
	s, mux, _, _ := setupTestServer(t)
	w := newBlockingResponseWriter()
	done := make(chan struct{})
	go func() { mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/local", nil)); close(done) }()
	defer func() { w.unblock(); <-done }()
	select {
	case <-w.started:
	case <-time.After(2 * time.Second):
		t.Fatal("local didn't reach writer")
	}
	requireConfigLockFree(t, s)
	writeDone := make(chan int, 1)
	go func() {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/raw-rules", strings.NewReader(`{"rule":"DOMAIN,a.example,DIRECT"}`)))
		writeDone <- rec.Code
	}()
	select {
	case code := <-writeDone:
		if code != 200 {
			t.Errorf("write = %d", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("write blocked on reader")
	}
}

func TestExternalFileChangeAndHead(t *testing.T) {
	_, mux, path, _ := setupTestServer(t)
	for _, tc := range []struct {
		data, needle string
		want         int
	}{
		{"rules: [MATCH, DIRECT]", "DIRECT", 200},
		{"rules: [", "", 500},
		{"rules: ['DOMAIN,outside.example,DIRECT']", "outside.example", 200},
	} {
		if err := os.WriteFile(path+".external", []byte(tc.data), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".external", path); err != nil {
			t.Fatal(err)
		}
		for _, method := range []string{"GET", "HEAD"} {
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(method, "/api/local", nil))
			if rec.Code != tc.want || (method == "GET" && tc.want == 200 && !strings.Contains(rec.Body.String(), tc.needle)) || (method == "HEAD" && rec.Body.Len() != 0) {
				t.Errorf("%s: got %d %q", method, rec.Code, rec.Body.String())
			}
		}
	}
}

func TestPreviewSaturationAndCancel(t *testing.T) {
	const configText = "rules: []\nrule-providers:\n  r:\n    type: http\n    format: text\n    url: https://preview.example/rules.txt\n"
	s, mux, _, _ := newRuleCacheServer(t, configText, "", nil)
	started := make(chan struct{}, 5)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var calls atomic.Int32
	s.previewClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		started <- struct{}{}
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	req := func(ctx context.Context) chan int {
		ch := make(chan int, 1)
		go func() {
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequestWithContext(ctx, "POST", "/api/rules/preview", strings.NewReader(`{"provider":"r"}`)))
			ch <- w.Code
		}()
		return ch
	}
	a, b := req(ctx), req(ctx)
	for range 2 {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("preview not started")
		}
	}
	c := req(ctx)
	select {
	case code := <-c:
		if code != 429 {
			t.Errorf("saturation returned %d", code)
		}
	case <-started:
		t.Fatal("over-capacity preview reached upstream")
	case <-time.After(2 * time.Second):
		t.Fatal("excess preview queued")
	}
	cancel()
	<-a
	<-b
	nextCtx, stop := context.WithCancel(t.Context())
	defer stop()
	d := req(nextCtx)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("slot not released")
	}
	stop()
	<-d
	if calls.Load() != 3 {
		t.Errorf("upstream calls=%d", calls.Load())
	}
}

func TestCommittedApplySurvivesDisconnectWithDeadline(t *testing.T) {
	s, mux, _, _ := setupTestServer(t)
	s.apply = nil
	entered := make(chan context.Context, 1)
	release := make(chan struct{})
	s.httpClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/rules" {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"rules":[{"type":"Domain","payload":"a.example","proxy":"DIRECT"},{"type":"Match","payload":"","proxy":"DIRECT"}]}`)), Header: make(http.Header), Request: r}, nil
		}
		entered <- r.Context()
		<-release
		return &http.Response{StatusCode: 204, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header), Request: r}, nil
	})}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan int, 1)
	go func() {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, "POST", "/api/raw-rules", strings.NewReader(`{"rule":"DOMAIN,a.example,DIRECT"}`)))
		done <- rec.Code
	}()
	var committed context.Context
	select {
	case committed = <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("commit did not reach apply")
	}
	cancel()
	if deadline, ok := committed.Deadline(); !ok || time.Until(deadline) <= 0 {
		t.Error("apply has no independent deadline")
	}
	if committed.Err() != nil {
		t.Errorf("browser cancellation canceled committed apply: %v", committed.Err())
	}
	close(release)
	if code := <-done; code != 200 {
		t.Errorf("apply failed: %d", code)
	}
}

func TestSnapshotReusedAndStatusNeverParses(t *testing.T) {
	s, mux, path, _ := setupTestServer(t)
	s.mihomoAPI = newStatusController(t).URL
	get := func(method, path string) int {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w.Code
	}
	initial := s.published.Load()
	if initial == nil {
		t.Fatal("no initial snapshot")
	}
	for _, p := range []string{"/api/local", "/api/quic/global", "/api/catalog", "/api/mihomo/status"} {
		for _, method := range []string{"GET", "HEAD"} {
			if get(method, p) != 200 {
				t.Fatalf("%s %s failed", method, p)
			}
		}
	}
	if initial != s.published.Load() {
		t.Fatal("unchanged generation replaced")
	}
	if err := os.WriteFile(path, []byte("rules: ["), 0600); err != nil {
		t.Fatal(err)
	}
	if get("GET", "/api/mihomo/status") != 200 || s.published.Load() != initial {
		t.Fatal("poll replaced prior publication")
	}
	if get("GET", "/api/local") != 500 || s.published.Load() != initial {
		t.Fatal("invalid source replaced valid publication")
	}
}

func TestSlowExternalRequestAllowsConcurrentCRUD(t *testing.T) {
	for _, kind := range []string{"catalog", "preview"} {
		t.Run(kind, func(t *testing.T) {
			const cfg = "rules: []\nrule-providers:\n  r:\n    type: http\n    format: text\n    url: https://preview.example/rules.txt\n"
			s, mux, _, _ := newRuleCacheServer(t, cfg, "", func() error { return nil })
			s.mihomoAPI = newStatusController(t).URL
			started, release := make(chan struct{}), make(chan struct{})
			var path, body string
			switch kind {
			case "preview":
				path, body = "/api/rules/preview", `{"provider":"r"}`
				s.previewClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					close(started)
					<-release
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("+.example.org\n")), Header: make(http.Header), Request: r}, nil
				})}
			case "catalog":
				path = "/api/catalog/refresh"
				s.catalog = catalog.NewCatalog("test/fixture", "main", "", time.Hour, "")
				s.catalog.SetTransportForTest(catalogTransportFunc(func(r *http.Request) (*http.Response, error) {
					close(started)
					<-release
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"tree":[{"path":"geosite/fixture.mrs","type":"blob"}]}`)), Header: make(http.Header), Request: r}, nil
				}))
			}
			done := make(chan struct{})
			go func() {
				w := httptest.NewRecorder()
				mux.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader(body)))
				close(done)
			}()
			defer func() { close(release); <-done }()
			select {
			case <-started:
			case <-time.After(2 * time.Second):
				t.Fatal("upstream not reached")
			}
			written := make(chan int, 1)
			go func() {
				rec := httptest.NewRecorder()
				mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/raw-rules", strings.NewReader(`{"rule":"DOMAIN,a.example,DIRECT"}`)))
				written <- rec.Code
			}()
			requireResponsiveStatus(t, mux)
			select {
			case code := <-written:
				if code != 200 {
					t.Errorf("write status=%d", code)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("write blocked by external request")
			}
		})
	}
}

func TestSnapshotHidesUnconfirmedWrite(t *testing.T) {
	s, mux, _, _ := setupTestServer(t)
	started, release := make(chan struct{}), make(chan struct{})
	s.apply = func() error { close(started); <-release; return nil }
	mutation := make(chan int, 1)
	go func() {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/raw-rules", strings.NewReader(`{"rule":"DOMAIN,pending.example,DIRECT"}`)))
		mutation <- w.Code
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("apply never started")
	}
	local := func() string {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/local", nil))
		return w.Body.String()
	}
	reply := make(chan string, 1)
	go func() { reply <- local() }()
	select {
	case body := <-reply:
		if strings.Contains(body, "pending.example") {
			t.Error("exposed unconfirmed edit")
		}
	case <-time.After(2 * time.Second):
		t.Error("read blocked on apply")
	}
	close(release)
	if <-mutation != 200 || !strings.Contains(local(), "pending.example") {
		t.Error("successful edit not published")
	}
}

func TestRollbackHasSeparateDeadlineAfterDisconnect(t *testing.T) {
	s, mux, path, _ := setupTestServer(t)
	s.apply = nil
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	var first, recovery time.Time
	var calls atomic.Int32
	s.httpClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/rules" {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"rules":[{"type":"Match","payload":"","proxy":"DIRECT"}]}`)), Header: make(http.Header), Request: r}, nil
		}
		deadline, ok := r.Context().Deadline()
		if !ok {
			t.Error("controller request lacks deadline")
		}
		n := calls.Add(1)
		if n == 1 {
			first = deadline
			close(started)
			<-release
		}
		code := 503
		if n == 4 {
			recovery = deadline
			code = 204
		}
		if r.Context().Err() != nil {
			t.Errorf("caller canceled committed transaction: %v", r.Context().Err())
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header), Request: r}, nil
	})}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan int, 1)
	go func() {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(ctx, "POST", "/api/raw-rules", strings.NewReader(`{"rule":"DOMAIN,recovery.example,DIRECT"}`)))
		done <- w.Code
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("no apply")
	}
	cancel()
	close(release)
	if code := <-done; code != 502 {
		t.Errorf("failed apply returned %d", code)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(old) || calls.Load() != 4 || !recovery.After(first) {
		t.Fatalf("invalid recovery: calls=%d, restored=%t, fresh deadline=%t", calls.Load(), string(after) == string(old), recovery.After(first))
	}
}

func TestEffectiveFileReplacementRefreshesSnapshot(t *testing.T) {
	s, mux, path, _ := setupTestServer(t)
	s.mode = "nikki"
	s.effectivePath = path + ".runtime"
	for _, name := range []string{"first", "other"} {
		if err := os.WriteFile(s.effectivePath+".new", []byte("proxies: [{name: "+name+", type: direct}]\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(s.effectivePath+".new", s.effectivePath); err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/local", nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), name) {
			t.Fatalf("no runtime refresh for %s: %d %q", name, w.Code, w.Body.String())
		}
	}
}

func TestPreviewConcurrencyOverride(t *testing.T) {
	for _, n := range []int{1, 8, MaxPreviewConcurrency} {
		if slots := cap(New(Config{PreviewConcurrency: n}).previewSlots); slots != n {
			t.Errorf("asked for %d previews; got %d", n, slots)
		}
	}
}
