package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"os"
	"regexp"
	"strconv"
	"strings"
)

type adminAccess struct {
	listenAddr  string
	healthHosts map[string]bool
	adminHosts  map[string]bool
	scheme      string
	defaultPort string
	passwordSum [sha256.Size]byte
	noAuth      bool
	insecureLAN bool
}

func loadAdminAccess(bind, port string, noAuth bool) (adminAccess, error) {
	var insecure bool
	if value := os.Getenv("MIRU_ALLOW_INSECURE_HTTP"); value != "" {
		var err error
		insecure, err = strconv.ParseBool(value)
		if err != nil {
			return adminAccess{}, errors.New("MIRU_ALLOW_INSECURE_HTTP must be a boolean")
		}
	}
	return newAdminAccess(bind, port, os.Getenv("MIRU_PASSWORD"), noAuth, insecure, os.Getenv("MIRU_ADMIN_ORIGIN"))
}

func newAdminAccess(bind, port, password string, noAuth, insecure bool, origin string) (adminAccess, error) {
	ip, err := netip.ParseAddr(bind)
	if err != nil || ip.Zone() != "" || ip.Is4In6() {
		return adminAccess{}, errors.New("admin bind must be a literal IPv4 or IPv6 address, without brackets or zone")
	}
	port = canonicalPort(port)
	if port == "" {
		return adminAccess{}, errors.New("admin port must be between 1 and 65535")
	}
	if noAuth {
		if password != "" {
			return adminAccess{}, errors.New("passwordless admin access requires an unset MIRU_PASSWORD; otherwise disable MIRU_NO_AUTH and set MIRU_PASSWORD")
		}
	} else if password == "" {
		return adminAccess{}, errors.New("set MIRU_PASSWORD or explicitly enable MIRU_NO_AUTH")
	}

	a := adminAccess{
		listenAddr: net.JoinHostPort(ip.String(), port), healthHosts: make(map[string]bool),
		adminHosts: make(map[string]bool), scheme: "http", defaultPort: "80",
		passwordSum: sha256.Sum256([]byte(password)), noAuth: noAuth,
	}
	if ip.IsUnspecified() {
		probeIP := "127.0.0.1"
		if ip.Is6() {
			probeIP = "::1"
		}
		a.healthHosts[net.JoinHostPort(probeIP, port)] = true
	} else {
		a.healthHosts[a.listenAddr] = true
	}
	if ip.IsLoopback() {
		a.healthHosts[net.JoinHostPort("localhost", port)] = true
	}

	var scheme, host string
	if origin != "" {
		scheme, host = parseOrigin(origin)
		if host == "" {
			return adminAccess{}, errors.New("MIRU_ADMIN_ORIGIN must be a single HTTP or HTTPS origin without a path")
		}
	}
	if scheme == "https" {
		name, publicPort, _ := net.SplitHostPort(host)
		ambiguous := a.healthHosts[host] || (publicPort == "443" && a.healthHosts[net.JoinHostPort(name, "80")])
		if !ip.IsLoopback() || noAuth || insecure || ambiguous {
			return adminAccess{}, errors.New("HTTPS proxy mode requires authenticated loopback, a distinct public authority, and no cleartext opt-in")
		}
		a.scheme, a.defaultPort = "https", "443"
		a.adminHosts[host] = true
		return a, nil
	}
	if ip.IsLoopback() && insecure {
		return adminAccess{}, errors.New("do not set MIRU_ALLOW_INSECURE_HTTP on loopback")
	}
	a.insecureLAN = !ip.IsLoopback()
	if ip.IsUnspecified() && (host == "" || a.healthHosts[host]) {
		return adminAccess{}, errors.New("wildcard bind requires an explicit HTTP MIRU_ADMIN_ORIGIN distinct from the loopback health authority")
	}
	if !ip.IsUnspecified() {
		for authority := range a.healthHosts {
			a.adminHosts[authority] = true
		}
	}
	if host != "" {
		_, originPort, _ := net.SplitHostPort(host)
		if originPort != port {
			return adminAccess{}, errors.New("direct HTTP MIRU_ADMIN_ORIGIN must match the listener port")
		}
		a.adminHosts[host] = true
	}
	return a, nil
}

func (a adminAccess) wrap(next http.Handler, version string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		host := canonicalAuthority(r.Host, a.defaultPort)
		healthHost := a.healthHosts[canonicalAuthority(r.Host, "80")]
		if !a.adminHosts[host] && !healthHost {
			http.Error(w, "Unrecognized admin host", http.StatusBadRequest)
			return
		}
		if healthHost && r.Method == http.MethodGet && r.URL.EscapedPath() == "/healthz" {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte("miru " + version + "\n"))
			return
		}
		if !a.adminHosts[host] {
			http.NotFound(w, r)
			return
		}
		if !a.noAuth {
			user, password, ok := r.BasicAuth()
			sum := sha256.Sum256([]byte(password))
			if !ok || user != "miru" || subtle.ConstantTimeCompare(sum[:], a.passwordSum[:]) != 1 {
				w.Header().Set("WWW-Authenticate", `Basic realm="Miru"`)
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			origins := r.Header.Values("Origin")
			originScheme, originHost := parseOrigin(r.Header.Get("Origin"))
			if len(origins) != 1 || a.scheme != originScheme || host != originHost {
				http.Error(w, "Admin action requires a trusted Origin", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func parseOrigin(origin string) (scheme, authority string) {
	scheme, raw, _ := strings.Cut(origin, "://")
	switch scheme {
	case "http":
		return scheme, canonicalAuthority(raw, "80")
	case "https":
		return scheme, canonicalAuthority(raw, "443")
	default:
		return "", ""
	}
}

var dnsName = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$`)

func canonicalAuthority(raw, defaultPort string) string {
	host, port := raw, defaultPort
	bracketed := strings.HasPrefix(raw, "[")
	if bracketed && strings.HasSuffix(raw, "]") {
		host = raw[1 : len(raw)-1]
	} else if strings.Contains(raw, ":") {
		var err error
		host, port, err = net.SplitHostPort(raw)
		if err != nil {
			return ""
		}
	}
	port = canonicalPort(port)
	if port == "" {
		return ""
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if bracketed != ip.Is6() || ip.Zone() != "" || ip.Is4In6() {
			return ""
		}
		host = ip.String()
	} else if bracketed || len(host) > 253 || !dnsName.MatchString(host) {
		return ""
	}
	return net.JoinHostPort(strings.ToLower(host), port)
}

func canonicalPort(raw string) string {
	port, err := strconv.ParseUint(raw, 10, 16)
	if err != nil || port == 0 {
		return ""
	}
	return strconv.FormatUint(port, 10)
}
