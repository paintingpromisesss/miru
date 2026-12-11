package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"time"

	"miru/internal/urlpolicy"
)

const (
	previewDialTimeout  = 8 * time.Second
	previewFetchTimeout = 20 * time.Second
	previewRedirects    = 5
)

type previewResolver func(context.Context, string, string) ([]netip.Addr, error)
type previewDial func(context.Context, string, string) (net.Conn, error)

func newPublicPreviewClient(resolve previewResolver, dial previewDial) *http.Client {
	if resolve == nil {
		resolve = net.DefaultResolver.LookupNetIP
	}
	if dial == nil {
		dialer := &net.Dialer{Timeout: previewDialTimeout}
		dial = dialer.DialContext
	}
	transport := &http.Transport{
		Proxy:                 nil,
		DisableKeepAlives:     true,
		TLSHandshakeTimeout:   previewDialTimeout,
		ResponseHeaderTimeout: previewFetchTimeout,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, errors.New("invalid preview destination")
			}
			addrs, err := resolve(ctx, "ip", host)
			if err != nil {
				return nil, errors.New("preview destination did not resolve")
			}
			if err := urlpolicy.ScreenAddresses(addrs); err != nil {
				return nil, err
			}
			var last error
			for _, addr := range addrs {
				conn, err := dial(ctx, network, net.JoinHostPort(addr.String(), port))
				if err == nil {
					return conn, nil
				}
				last = err
			}
			if last == nil {
				last = errors.New("no public preview address")
			}
			return nil, last
		},
	}
	return &http.Client{
		Transport:     transport,
		Timeout:       previewFetchTimeout,
		CheckRedirect: checkPreviewRedirect,
	}
}

func checkPreviewRedirect(req *http.Request, via []*http.Request) error {
	// net/http otherwise sends the previous URL (including subscription path/query) to the mirror.
	req.Header.Del("Referer")
	if len(via) >= previewRedirects {
		return errors.New("preview redirect limit exceeded")
	}
	if _, err := urlpolicy.ParsePublic(req.URL.String()); err != nil {
		return err
	}
	if len(via) > 0 && via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return errors.New("preview redirect must not downgrade https")
	}
	return nil
}

func publicPreviewClient() *http.Client {
	return newPublicPreviewClient(nil, nil)
}

func (s *Server) previewHTTPClient() *http.Client {
	if s.previewClient != nil {
		return s.previewClient
	}
	return publicPreviewClient()
}
