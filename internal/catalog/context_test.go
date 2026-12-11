package catalog

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

type catalogTransportFunc func(*http.Request) (*http.Response, error)

func (f catalogTransportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// blockedBody keeps a response body open until the request context is canceled,
// then reports that cancellation to the reader.
type blockedBody struct {
	ctx    context.Context
	closed chan struct{}
	once   sync.Once
}

func newBlockedBody(ctx context.Context) *blockedBody {
	return &blockedBody{ctx: ctx, closed: make(chan struct{})}
}

func (b *blockedBody) Read([]byte) (int, error) {
	<-b.ctx.Done()
	return 0, b.ctx.Err()
}

func (b *blockedBody) Close() error {
	b.once.Do(func() { close(b.closed) })
	return nil
}

type trackedBody struct {
	io.Reader
	mu     sync.Mutex
	closed bool
}

func (b *trackedBody) Close() error {
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
	return nil
}

func (b *trackedBody) wasClosed() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.closed
}

func sameSnapshot(a, b Snapshot) bool {
	if a.LoadedAt != b.LoadedAt || a.Generation != b.Generation || a.Stale != b.Stale || a.Failed != b.Failed || len(a.Files) != len(b.Files) {
		return false
	}
	for i := range a.Files {
		if a.Files[i] != b.Files[i] {
			return false
		}
	}
	return true
}

func TestRefreshCancellationStopsBlockedBodyAndKeepsSnapshot(t *testing.T) {
	cat := NewCatalog("fixture/catalog", "main", "", time.Hour, "")
	cat.SetFilesForTest([]GitHubFile{{Name: "last-good", Path: "last-good.mrs"}})
	before := cat.Snapshot()

	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	var body *blockedBody
	var requestCtx context.Context
	cat.SetTransportForTest(catalogTransportFunc(func(r *http.Request) (*http.Response, error) {
		requestCtx = r.Context()
		body = newBlockedBody(r.Context())
		close(started)
		return &http.Response{StatusCode: http.StatusOK, Body: body, Header: make(http.Header)}, nil
	}))

	errs := make(chan error, 1)
	go func() { errs <- cat.Refresh(ctx) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("refresh did not reach the transport")
	}
	cancel()

	select {
	case err := <-errs:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Refresh error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("refresh did not stop after cancellation")
	}
	if requestCtx.Err() == nil {
		t.Fatal("cancellation did not reach the transport")
	}
	select {
	case <-body.closed:
	default:
		t.Fatal("canceled refresh left the response body open")
	}
	if after := cat.Snapshot(); !sameSnapshot(before, after) {
		t.Fatalf("canceled refresh replaced the last good snapshot: before=%+v after=%+v", before, after)
	}
}

func TestRefreshCancellationSkipsGitHubFallback(t *testing.T) {
	cat := NewCatalog("MetaCubeX/meta-rules-dat", "meta", "", time.Hour, "")
	cat.SetFilesForTest([]GitHubFile{{Name: "last-good", Path: "last-good.mrs"}})
	before := cat.Snapshot()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	var firstBody *trackedBody
	cat.SetTransportForTest(catalogTransportFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls != 1 {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"tree":[]}`)), Header: make(http.Header)}, nil
		}
		firstBody = &trackedBody{Reader: strings.NewReader(`{"message":"not found"}`)}
		cancel()
		return &http.Response{StatusCode: http.StatusNotFound, Body: firstBody, Header: make(http.Header)}, nil
	}))

	if err := cat.Refresh(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Refresh error = %v, want context.Canceled", err)
	}
	if calls != 1 {
		t.Fatalf("canceled tree requested the fallback: %d upstream calls", calls)
	}
	if !firstBody.wasClosed() {
		t.Fatal("canceled tree left the response body open")
	}
	if after := cat.Snapshot(); !sameSnapshot(before, after) {
		t.Fatalf("canceled fallback replaced the last good snapshot: before=%+v after=%+v", before, after)
	}
}

func TestTachyonRefreshUsesRequestContext(t *testing.T) {
	cat := NewCatalog("paintingpromisesss/tachyon-mihomo", "generated", "", time.Hour, "")
	cat.SetFilesForTest([]GitHubFile{{Name: "last-good", Path: "last-good.mrs"}})
	before := cat.Snapshot()

	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	var body *blockedBody
	var requestCtx context.Context
	var requestedPath string
	cat.SetTransportForTest(catalogTransportFunc(func(r *http.Request) (*http.Response, error) {
		requestCtx = r.Context()
		requestedPath = r.URL.Path
		body = newBlockedBody(r.Context())
		close(started)
		return &http.Response{StatusCode: http.StatusOK, Body: body, Header: make(http.Header)}, nil
	}))

	errs := make(chan error, 1)
	go func() { errs <- cat.Refresh(ctx) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("Tachyon refresh did not reach the transport")
	}
	cancel()

	select {
	case err := <-errs:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Refresh error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Tachyon refresh did not stop after cancellation")
	}
	if requestedPath != "/paintingpromisesss/tachyon-mihomo/generated/manifest.json" {
		t.Fatalf("unexpected manifest path %q", requestedPath)
	}
	if requestCtx.Err() == nil {
		t.Fatal("cancellation did not reach the Tachyon transport")
	}
	select {
	case <-body.closed:
	default:
		t.Fatal("canceled Tachyon refresh left the response body open")
	}
	if after := cat.Snapshot(); !sameSnapshot(before, after) {
		t.Fatalf("canceled Tachyon refresh replaced the last good snapshot: before=%+v after=%+v", before, after)
	}
}
