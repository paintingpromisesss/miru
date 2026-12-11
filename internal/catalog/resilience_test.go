package catalog

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func treeReply(code int) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(`{"tree":[{"path":"sample.mrs","type":"blob"}]}`)), Header: make(http.Header)}
}
func TestConcurrentRefreshOneUpstreamAndIndependentCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cat := NewCatalog("fixture/repo", "main", "", time.Hour, "")
		var calls atomic.Int32
		release := make(chan struct{})
		cat.SetTransportForTest(catalogTransportFunc(func(r *http.Request) (*http.Response, error) {
			calls.Add(1)
			select {
			case <-release:
				return treeReply(200), nil
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		}))
		a, cancel := context.WithCancel(t.Context())
		defer cancel()
		first, second := make(chan error, 1), make(chan error, 1)
		go func() { first <- cat.Refresh(a) }()
		synctest.Wait()
		go func() { second <- cat.Refresh(t.Context()) }()
		synctest.Wait()
		if got := calls.Load(); got != 1 {
			t.Errorf("overlapping refreshes made %d upstream calls; want 1", got)
		}
		cancel()
		if err := <-first; !errors.Is(err, context.Canceled) {
			t.Errorf("first: %v", err)
		}
		synctest.Wait()
		close(release)
		if err := <-second; err != nil {
			t.Errorf("remaining caller: %v", err)
		}
		if got := cat.Snapshot(); got.Generation != 1 || len(got.Files) != 1 || got.Failed {
			t.Errorf("incorrect shared result: %+v", got)
		}
	})
}

func TestFailureCooldownPreservesSnapshotThenAllowsRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cat := NewCatalog("fixture/repo", "main", "", time.Hour, "")
		n := 0
		code := 200
		cat.SetTransportForTest(catalogTransportFunc(func(*http.Request) (*http.Response, error) { n++; return treeReply(code), nil }))
		if err := cat.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
		old := cat.Snapshot()
		code = 503
		if err := cat.Refresh(t.Context()); err == nil {
			t.Fatal("failure accepted")
		}
		for range 4 {
			_ = cat.Snapshot()
			if err := cat.Refresh(t.Context()); err == nil {
				t.Fatal("failure forgotten during cooldown")
			}
		}
		if n != 2 {
			t.Errorf("after failure, reads/retries made %d upstream calls; want 2 total", n)
		}
		bad := cat.Snapshot()
		if !bad.Failed || !bad.Stale || bad.LoadedAt != old.LoadedAt || bad.Generation != old.Generation || len(bad.Files) != 1 {
			t.Errorf("lost cache state: %+v", bad)
		}
		code = 200
		time.Sleep(31 * time.Second)
		if err := cat.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
		if fresh := cat.Snapshot(); fresh.Generation != old.Generation+1 || fresh.Failed || fresh.Stale || !fresh.LoadedAt.After(old.LoadedAt) {
			t.Errorf("did not recover: %+v", fresh)
		}
	})
}

func TestMetaCubeXSubtreeFailureDoesNotRequestAnotherTree(t *testing.T) {
	cat := NewCatalog("MetaCubeX/meta-rules-dat", "meta", "", time.Hour, "")
	n := 0
	cat.SetTransportForTest(catalogTransportFunc(func(*http.Request) (*http.Response, error) { n++; return treeReply(404), nil }))
	if err := cat.Refresh(t.Context()); err == nil || n != 1 {
		t.Fatalf("calls=%d, error=%v; want one failed fetch", n, err)
	}
}
