package server

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

// Never use a controller URL containing credentials, parameters or paths.
func ValidControllerOrigin(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Path != "" && u.Path != "/" || u.Scheme != "http" && u.Scheme != "https" || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if n := u.Port(); n != "" {
		v, e := strconv.ParseUint(n, 10, 16)
		return e == nil && v > 0
	}
	return true
}

func localControllerOrigin(listen string) string {
	h, p, e := net.SplitHostPort(listen)
	if e != nil {
		return ""
	}
	port, e := strconv.ParseUint(p, 10, 16)
	if e != nil || port == 0 {
		return ""
	}
	var host string
	switch strings.ToLower(h) {
	case "", "*", "localhost":
		host = "127.0.0.1"
	default:
		addr, err := netip.ParseAddr(h)
		if err != nil || addr.Zone() != "" {
			return ""
		}
		switch {
		case addr.IsUnspecified():
			host = "127.0.0.1"
			if addr.Is6() {
				host = "::1"
			}
		case addr.IsLoopback():
			host = addr.String()
		default:
			addrs, _ := net.InterfaceAddrs()
			for _, owned := range addrs {
				if pref, e := netip.ParsePrefix(owned.String()); e == nil && pref.Addr().Unmap() == addr.Unmap() {
					host = addr.String()
					break
				}
			}
			if host == "" {
				return ""
			}
		}
	}
	return "http://" + net.JoinHostPort(host, strconv.FormatUint(port, 10))
}

type controllerConnection struct{ origin, secret string }

func (s *Server) connectionFor(snap *configSnapshot) controllerConnection {
	c := controllerConnection{origin: s.mihomoAPI, secret: s.mihomoSecret}
	if snap != nil {
		if c.origin == "" && s.mode == "nikki" {
			c.origin = snap.effectiveOrigin
		}
		if c.secret == "" {
			if s.mode == "nikki" && snap.effective != nil {
				c.secret = snap.effectiveSecret
			} else {
				c.secret = snap.sourceSecret
			}
		}
	}
	return c
}

type connectionCtxKey struct{}

func (s *Server) operationConnection(ctx context.Context) controllerConnection {
	if current, ok := ctx.Value(connectionCtxKey{}).(controllerConnection); ok {
		return current
	}
	return s.connectionFor(s.published.Load())
}
func (c controllerConnection) request(ctx context.Context, method, path string, body *strings.Reader) (*http.Request, error) {
	var r *http.Request
	var err error
	if body == nil {
		r, err = http.NewRequestWithContext(ctx, method, c.origin+path, nil)
	} else {
		r, err = http.NewRequestWithContext(ctx, method, c.origin+path, body)
	}
	if err == nil && c.secret != "" {
		r.Header.Set("Authorization", "Bearer "+c.secret)
	}
	return r, err
}
func (s *Server) controllerDo(r *http.Request) (*http.Response, error) {
	c := *s.httpClient
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return c.Do(r)
}
