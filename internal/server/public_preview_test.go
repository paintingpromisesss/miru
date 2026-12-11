package server

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func publicResolver(addrs ...string) previewResolver {
	return func(context.Context, string, string) ([]netip.Addr, error) {
		out := make([]netip.Addr, 0, len(addrs))
		for _, raw := range addrs {
			out = append(out, netip.MustParseAddr(raw))
		}
		return out, nil
	}
}

func dialTo(t *testing.T, target string, dials *atomic.Int32) previewDial {
	t.Helper()
	return func(ctx context.Context, network, _ string) (net.Conn, error) {
		dials.Add(1)
		var d net.Dialer
		return d.DialContext(ctx, network, target)
	}
}

func TestPreviewClientFetchesOnlyScreenedAddresses(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer upstream.Close()

	var dials atomic.Int32
	client := newPublicPreviewClient(
		publicResolver("93.184.216.34"),
		dialTo(t, upstream.Listener.Addr().String(), &dials),
	)
	if tr, ok := client.Transport.(*http.Transport); !ok || tr.Proxy != nil {
		t.Fatal("preview transport must not inherit a proxy")
	}
	resp, err := client.Get("http://preview.example/rules.mrs")
	if err != nil {
		t.Fatalf("allowed fetch failed: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "ok" || dials.Load() != 1 {
		t.Fatalf("unexpected fetch: body=%q dials=%d", body, dials.Load())
	}
}

func TestPreviewClientRefusesNonPublicAnswersBeforeDial(t *testing.T) {
	for _, tc := range []struct {
		name   string
		addrs  []string
		diales int32
	}{
		{"private", []string{"10.0.0.1"}, 0},
		{"loopback", []string{"127.0.0.1"}, 0},
		{"mixed", []string{"93.184.216.34", "10.0.0.1"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var dials atomic.Int32
			client := newPublicPreviewClient(
				publicResolver(tc.addrs...),
				func(context.Context, string, string) (net.Conn, error) {
					dials.Add(1)
					return nil, io.EOF
				},
			)
			if _, err := client.Get("http://preview.example/rules.mrs"); err == nil {
				t.Fatal("non-public destination was accepted")
			}
			if dials.Load() != tc.diales {
				t.Fatalf("dialed %d times, want %d", dials.Load(), tc.diales)
			}
		})
	}
}

func TestPreviewRedirectRescreensEachHop(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://blocked.example/rules.mrs", http.StatusFound)
	}))
	defer upstream.Close()

	var dials atomic.Int32
	resolve := func(_ context.Context, _, host string) ([]netip.Addr, error) {
		if host == "blocked.example" {
			return []netip.Addr{netip.MustParseAddr("10.0.0.1")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
	}
	client := newPublicPreviewClient(resolve, dialTo(t, upstream.Listener.Addr().String(), &dials))
	if _, err := client.Get("http://preview.example/rules.mrs"); err == nil {
		t.Fatal("redirect to a non-public destination was followed")
	}
	if dials.Load() != 1 {
		t.Fatalf("dial attempted for refused redirect: %d", dials.Load())
	}
}

func TestPreviewRedirectPolicy(t *testing.T) {
	mustURL := func(raw string) *url.URL {
		t.Helper()
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	httpsVia := []*http.Request{{URL: mustURL("https://example.com/start")}}
	if err := checkPreviewRedirect(&http.Request{URL: mustURL("https://example.com/next")}, httpsVia); err != nil {
		t.Fatalf("allowed https redirect refused: %v", err)
	}
	for _, raw := range []string{
		"http://example.com/next",
		"https://user:pass@example.com/next",
		"https://example.com/next#fragment",
		"http://127.0.0.1/next",
	} {
		if err := checkPreviewRedirect(&http.Request{URL: mustURL(raw)}, httpsVia); err == nil {
			t.Errorf("redirect to %q was accepted", raw)
		}
	}
}

func TestPreviewFetchStopsWithRequestContext(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer upstream.Close()

	var dials atomic.Int32
	client := newPublicPreviewClient(
		publicResolver("93.184.216.34"),
		dialTo(t, upstream.Listener.Addr().String(), &dials),
	)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://preview.example/slow", nil)
	if _, err := client.Do(req); err == nil {
		t.Fatal("slow fetch was not cancelled")
	}
}

func TestPreviewHandlerRejectsPrivateURLBeforeClient(t *testing.T) {
	const provider = `rules: []
rule-providers:
  remote:
    type: http
    behavior: domain
    format: mrs
    url: http://127.0.0.1/rules.mrs
`
	srv, mux, _, _ := newRuleCacheServer(t, provider, "", nil)
	var calls atomic.Int32
	srv.previewClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return nil, io.EOF
	})}
	rec := requestJSON(t, mux, http.MethodPost, "/api/rules/preview", []byte(`{"provider":"remote"}`))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("preview returned %d: %s", rec.Code, rec.Body.String())
	}
	if calls.Load() != 0 {
		t.Fatalf("preview client was called %d times for a refused URL", calls.Load())
	}
	if strings.Contains(rec.Body.String(), "127.0.0.1") {
		t.Fatalf("response leaked the refused URL: %s", rec.Body.String())
	}
}

func TestPreviewHandlerDoesNotForwardRequestCredentials(t *testing.T) {
	auth := make(chan string, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth <- r.Header.Get("Authorization")
		_, _ = io.WriteString(w, "+.example.com\n")
	}))
	defer upstream.Close()

	const provider = `rules: []
rule-providers:
  remote:
    type: http
    behavior: classical
    format: text
    url: http://preview.example/rules.txt
`
	srv, mux, _, _ := newRuleCacheServer(t, provider, "", nil)
	var dials atomic.Int32
	srv.previewClient = newPublicPreviewClient(
		publicResolver("93.184.216.34"),
		dialTo(t, upstream.Listener.Addr().String(), &dials),
	)

	rec := requestJSON(t, mux, http.MethodPost, "/api/rules/preview", []byte(`{"provider":"remote"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("preview returned %d: %s", rec.Code, rec.Body.String())
	}
	select {
	case got := <-auth:
		if got != "" {
			t.Fatalf("preview forwarded request credentials: %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("upstream did not receive the preview request")
	}
}

func TestPreviewRedirectOmitsPreviousSourceFromReferer(t *testing.T) {
	from, err := http.NewRequest("GET", "https://publisher.example/private/fixture?revision=fixture", nil)
	if err != nil {
		t.Fatal(err)
	}
	to, err := http.NewRequest("GET", "https://mirror.example/list.mrs", nil)
	if err != nil {
		t.Fatal(err)
	}
	// net/http sets Referer before invoking CheckRedirect.
	to.Header.Set("Referer", from.URL.String())
	if err := checkPreviewRedirect(to, []*http.Request{from}); err != nil {
		t.Fatal(err)
	}
	if to.Header.Get("Referer") != "" {
		t.Fatal("redirect forwarded the previous provider URL")
	}
}
