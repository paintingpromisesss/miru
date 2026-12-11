package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAdminAccessSettings(t *testing.T) {
	for _, tc := range []struct {
		name, bind, port, password, origin string
		noAuth, insecure, allowed, lan     bool
	}{
		{name: "passworded loopback", bind: "127.0.0.1", port: "8787", password: "fixture", allowed: true},
		{name: "implicit passwordless", bind: "127.0.0.1", port: "8787"},
		{name: "explicit passwordless IPv6", bind: "::1", port: "8787", noAuth: true, allowed: true},
		{name: "explicit passwordless LAN", bind: "192.0.2.10", port: "8787", noAuth: true, allowed: true, lan: true},
		{name: "explicit passwordless LAN with opt-in", bind: "192.0.2.10", port: "8787", noAuth: true, insecure: true, allowed: true, lan: true},
		{name: "conflicting authentication", bind: "::1", port: "8787", password: "fixture", noAuth: true},
		{name: "passwordless LAN with password", bind: "192.0.2.10", port: "8787", password: "fixture", noAuth: true},
		{name: "legacy authenticated LAN", bind: "192.0.2.10", port: "8787", password: "fixture", allowed: true, lan: true},
		{name: "legacy authenticated LAN with origin", bind: "192.0.2.10", port: "8787", password: "fixture", origin: "http://lan.test:8787", allowed: true, lan: true},
		{name: "LAN with HTTP opt-in", bind: "192.0.2.10", port: "8787", password: "fixture", insecure: true, allowed: true, lan: true},
		{name: "wildcard without origin", bind: "0.0.0.0", port: "8787", password: "fixture", insecure: true},
		{name: "wildcard with origin", bind: "0.0.0.0", port: "8787", password: "fixture", insecure: true, origin: "http://lan.test:8787", allowed: true, lan: true},
		{name: "passwordless wildcard without origin", bind: "0.0.0.0", port: "8787", noAuth: true},
		{name: "passwordless wildcard with origin", bind: "0.0.0.0", port: "8787", noAuth: true, origin: "http://lan.test:8787", allowed: true, lan: true},
		{name: "proxy on loopback", bind: "127.0.0.1", port: "8787", password: "fixture", origin: "https://admin.test", allowed: true},
		{name: "proxy on LAN", bind: "192.0.2.10", port: "8787", password: "fixture", origin: "https://admin.test"},
		{name: "passwordless proxy", bind: "127.0.0.1", port: "8787", noAuth: true, origin: "https://admin.test"},
		{name: "proxy and HTTP opt-in", bind: "::1", port: "8787", password: "fixture", insecure: true, origin: "https://admin.test"},
		{name: "nonliteral bind", bind: "localhost", port: "8787", password: "fixture"},
		{name: "invalid port", bind: "::1", port: "65536", password: "fixture"},
		{name: "origin URL with path", bind: "::1", port: "8787", password: "fixture", origin: "https://admin.test/ui"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := newAdminAccess(tc.bind, tc.port, tc.password, tc.noAuth, tc.insecure, tc.origin)
			if (err == nil) != tc.allowed || (err == nil && got.insecureLAN != tc.lan) {
				t.Fatalf("allowed=%v, insecureLAN=%v, error=%v", err == nil, got.insecureLAN, err)
			}
		})
	}
}

func TestAdminRequestPolicy(t *testing.T) {
	const password = "fixture"
	const version = "v0.0.1-fixture"
	loopback, err := newAdminAccess("127.0.0.1", "8787", password, false, false, "")
	if err != nil {
		t.Fatal(err)
	}
	ipv6, err := newAdminAccess("::1", "8787", "", true, false, "")
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := newAdminAccess("127.0.0.1", "8787", password, false, false, "https://admin.test")
	if err != nil {
		t.Fatal(err)
	}
	wildcard, err := newAdminAccess("::", "8787", password, false, true, "http://lan.test:8787")
	if err != nil {
		t.Fatal(err)
	}
	lanNoAuth, err := newAdminAccess("192.0.2.10", "8787", "", true, false, "")
	if err != nil {
		t.Fatal(err)
	}
	lanAuth, err := newAdminAccess("192.0.2.10", "8787", password, false, false, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                         string
		access                       adminAccess
		method, host, path, password string
		origins                      []string
		status, calls                int
	}{
		{"health", loopback, "GET", "127.0.0.1:8787", "/healthz", "", nil, 200, 0},
		{"wrong health host", loopback, "GET", "other.test:8787", "/healthz", "", nil, 400, 0},
		{"HEAD not exempt", loopback, "HEAD", "127.0.0.1:8787", "/healthz", "", nil, 401, 0},
		{"wrong health port", loopback, "GET", "127.0.0.1:8788", "/healthz", "", nil, 400, 0},
		{"authenticated read", loopback, "GET", "LOCALHOST:8787", "/", password, nil, 204, 1},
		{"invalid password", loopback, "GET", "localhost:8787", "/", "incorrect", nil, 401, 0},
		{"auth before Origin", loopback, "POST", "localhost:8787", "/", "", nil, 401, 0},
		{"same origin action", loopback, "POST", "localhost:8787", "/", password, []string{"http://localhost:8787"}, 204, 1},
		{"missing Origin", loopback, "POST", "localhost:8787", "/", password, nil, 403, 0},
		{"opaque Origin", loopback, "POST", "localhost:8787", "/", password, []string{"null"}, 403, 0},
		{"malformed Origin", loopback, "POST", "localhost:8787", "/", password, []string{"http://localhost:8787/"}, 403, 0},
		{"multiple Origin headers", loopback, "POST", "localhost:8787", "/", password, []string{"http://localhost:8787", "http://localhost:8787"}, 403, 0},
		{"wrong Origin port", loopback, "POST", "localhost:8787", "/", password, []string{"http://localhost:8788"}, 403, 0},
		{"wrong Origin scheme", loopback, "POST", "localhost:8787", "/", password, []string{"https://localhost:8787"}, 403, 0},
		{"IPv6 authority", ipv6, "POST", "[::1]:8787", "/", "", []string{"http://[0:0:0:0:0:0:0:1]:8787"}, 204, 1},
		{"passwordless still checks Origin", ipv6, "POST", "[::1]:8787", "/", "", nil, 403, 0},
		{"proxy backend health", proxy, "GET", "127.0.0.1:8787", "/healthz", "", nil, 200, 0},
		{"proxy backend health only", proxy, "GET", "127.0.0.1:8787", "/", password, nil, 404, 0},
		{"proxy public requires auth", proxy, "GET", "admin.test", "/", "", nil, 401, 0},
		{"proxy public HTTPS action", proxy, "POST", "admin.test", "/", password, []string{"https://ADMIN.test:443"}, 204, 1},
		{"proxy ignores forwarded authority", proxy, "GET", "other.test", "/", password, nil, 400, 0},
		{"proxy ignores forwarded scheme", proxy, "POST", "admin.test", "/", password, []string{"http://admin.test"}, 403, 0},
		{"wildcard health", wildcard, "GET", "[::1]:8787", "/healthz", "", nil, 200, 0},
		{"wildcard configured LAN host", wildcard, "POST", "lan.test:8787", "/", password, []string{"http://lan.test:8787"}, 204, 1},
		{"wildcard health host not admin", wildcard, "GET", "[::1]:8787", "/", password, nil, 404, 0},
		{"passwordless LAN health", lanNoAuth, "GET", "192.0.2.10:8787", "/healthz", "", nil, 200, 0},
		{"passwordless LAN read", lanNoAuth, "GET", "192.0.2.10:8787", "/", "", nil, 204, 1},
		{"passwordless LAN action without Origin", lanNoAuth, "POST", "192.0.2.10:8787", "/", "", nil, 403, 0},
		{"passwordless LAN action", lanNoAuth, "POST", "192.0.2.10:8787", "/", "", []string{"http://192.0.2.10:8787"}, 204, 1},
		{"passwordless LAN rejects unknown host", lanNoAuth, "GET", "other.test:8787", "/", "", nil, 400, 0},
		{"legacy authenticated LAN read", lanAuth, "GET", "192.0.2.10:8787", "/", password, nil, 204, 1},
		{"legacy authenticated LAN requires auth", lanAuth, "GET", "192.0.2.10:8787", "/", "", nil, 401, 0},
		{"legacy authenticated LAN action", lanAuth, "POST", "192.0.2.10:8787", "/", password, []string{"http://192.0.2.10:8787"}, 204, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			h := tc.access.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.WriteHeader(http.StatusNoContent)
			}), version)
			r := httptest.NewRequest(tc.method, tc.path, nil)
			r.Host = tc.host
			if tc.password != "" {
				r.SetBasicAuth("miru", tc.password)
			}
			for _, origin := range tc.origins {
				r.Header.Add("Origin", origin)
			}
			r.Header.Set("Forwarded", "host=admin.test;proto=https")
			r.Header.Set("X-Forwarded-Host", "admin.test")
			r.Header.Set("X-Forwarded-Proto", "https")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.status || calls != tc.calls {
				t.Fatalf("got status %d and %d handler calls, want %d and %d", w.Code, calls, tc.status, tc.calls)
			}
			if tc.status == 200 && (w.Body.String() != "miru "+version+"\n" || w.Header().Get("Cache-Control") != "no-store") {
				t.Fatalf("unexpected health response: %q, %v", w.Body.String(), w.Header())
			}
			if tc.status == 401 && w.Header().Get("WWW-Authenticate") != `Basic realm="Miru"` {
				t.Fatal("missing Basic challenge")
			}
		})
	}
}
