// Package urlpolicy is the shared HTTP(S) destination policy for provider
// sources and public preview. It never resolves names or opens connections.
package urlpolicy

import (
	"errors"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

var (
	ErrNotPublic = errors.New("destination must be public")
)

var specialUse = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("224.0.0.0/4"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("::/128"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("ff00::/8"),
}

// PublicIP reports whether a resolved address may be contacted by a public
// preview or provider fetch.
func PublicIP(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.IsLoopback() ||
		addr.IsLinkLocalUnicast() || addr.IsMulticast() || addr.IsUnspecified() {
		return false
	}
	for _, prefix := range specialUse {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

// ScreenAddresses refuses an empty resolution and any address that is not
// public, including a mixed public/non-public answer.
func ScreenAddresses(addrs []netip.Addr) error {
	if len(addrs) == 0 {
		return errors.New("destination did not resolve")
	}
	for _, addr := range addrs {
		if !PublicIP(addr) {
			return ErrNotPublic
		}
	}
	return nil
}

// ParsePublic accepts an absolute HTTP(S) URL with a valid authority, no
// credentials, and no fragment. A literal destination must already be public.
func ParsePublic(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, errors.New("is not valid")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("must use http or https")
	}
	if u.Opaque != "" || u.Host == "" || u.Hostname() == "" || strings.HasSuffix(u.Host, ":") {
		return nil, errors.New("must have an authority")
	}
	if u.User != nil {
		return nil, errors.New("must not include credentials")
	}
	if u.Fragment != "" || u.RawFragment != "" {
		return nil, errors.New("must not include a fragment")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return nil, errors.New("port is not valid")
		}
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return nil, ErrNotPublic
	}
	if addr, err := netip.ParseAddr(host); err == nil && !PublicIP(addr) {
		return nil, ErrNotPublic
	}
	return u, nil
}
