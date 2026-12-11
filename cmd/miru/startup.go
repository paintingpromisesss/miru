package main

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"miru/internal/config"
)

// A check-only invocation goes through this exact path before the first
// filesystem side effect, network request, or opening the listener.
func loadStartupConfig(mode, path, runtime, proxy string) (*config.YAMLEditor, string, error) {
	if !filepath.IsAbs(path) {
		return nil, "", errors.New("configuration path must be absolute")
	}
	ed, err := config.LoadStartupProfile(path, mode)
	if err != nil {
		return nil, "", err
	}
	switch strings.ToLower(proxy) {
	case "none", "off", "direct":
		proxy = ""
	case "auto", "":
		source := ed
		if runtime != "" {
			run, e := config.LoadStartupProfile(runtime, "standalone")
			if e == nil {
				source = run
			} else if _, stat := os.Stat(runtime); !os.IsNotExist(stat) {
				return nil, "", errors.New("invalid effective configuration for auto proxy")
			}
		}
		proxy, err = source.CheckedInboundProxy()
		if err != nil {
			return nil, "", err
		}
	default:
		u, e := url.Parse(proxy)
		if e != nil || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5" && u.Scheme != "socks5h") || u.Hostname() == "" || u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.HasSuffix(u.Host, ":") || (u.Port() != "" && canonicalPort(u.Port()) == "") {
			return nil, "", errors.New("invalid catalog proxy URL (use HTTP(S), SOCKS5, auto or none)")
		}
	}
	return ed, proxy, nil
}
