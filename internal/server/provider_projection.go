package server

import (
	"strings"

	"miru/internal/config"
)

// Read responses carry source presence only. A stored URL may contain a
// subscription token in its path or query, so it is never serialized for
// display or reuse by a client.
type RuleProviderResponse struct {
	Refreshable   bool   `json:"refreshable"`
	CacheExists   bool   `json:"cache_exists"`
	CacheSize     int64  `json:"cache_size,omitempty"`
	Name          string `json:"name"`
	Type          string `json:"type"`
	Behavior      string `json:"behavior"`
	Format        string `json:"format"`
	Path          string `json:"path"`
	Interval      int    `json:"interval"`
	URLConfigured bool   `json:"url_configured"`
}

type HealthCheckResponse struct {
	Enable         bool   `json:"enable"`
	Interval       int    `json:"interval,omitempty"`
	Timeout        int    `json:"timeout,omitempty"`
	Lazy           *bool  `json:"lazy,omitempty"`
	ExpectedStatus string `json:"expected_status,omitempty"`
	URLConfigured  bool   `json:"url_configured"`
}

type ProxyProviderResponse struct {
	Refreshable   bool                 `json:"refreshable"`
	Name          string               `json:"name"`
	Type          string               `json:"type"`
	Path          string               `json:"path"`
	Interval      int                  `json:"interval,omitempty"`
	Filter        string               `json:"filter,omitempty"`
	ExcludeFilter string               `json:"exclude_filter,omitempty"`
	ExcludeType   string               `json:"exclude_type,omitempty"`
	Proxy         string               `json:"proxy,omitempty"`
	HealthCheck   *HealthCheckResponse `json:"health_check,omitempty"`
	URLConfigured bool                 `json:"url_configured"`
}

func projectRuleProviders(entries []config.RuleProviderEntry) []RuleProviderResponse {
	out := make([]RuleProviderResponse, len(entries))
	for i, entry := range entries {
		out[i] = RuleProviderResponse{
			Name:          entry.Name,
			Type:          entry.Type,
			Behavior:      entry.Behavior,
			Format:        entry.Format,
			Path:          entry.Path,
			Interval:      entry.Interval,
			URLConfigured: strings.TrimSpace(entry.URL) != "",
			Refreshable:   manualHTTPSource(entry.Type, entry.URL),
		}
	}
	return out
}

func projectProxyProviders(entries []config.ProxyProviderEntry) []ProxyProviderResponse {
	out := make([]ProxyProviderResponse, len(entries))
	for i, entry := range entries {
		out[i] = ProxyProviderResponse{
			Name:          entry.Name,
			Type:          entry.Type,
			Path:          entry.Path,
			Interval:      entry.Interval,
			Filter:        entry.Filter,
			ExcludeFilter: entry.ExcludeFilter,
			ExcludeType:   entry.ExcludeType,
			Proxy:         entry.Proxy,
			URLConfigured: strings.TrimSpace(entry.URL) != "",
			Refreshable:   manualHTTPSource(entry.Type, entry.URL) && (entry.HealthCheck == nil || entry.HealthCheck.URL == "" || manualHTTPSource("http", entry.HealthCheck.URL)),
		}
		if entry.HealthCheck != nil {
			out[i].HealthCheck = &HealthCheckResponse{
				Enable:         entry.HealthCheck.Enable,
				Interval:       entry.HealthCheck.Interval,
				Timeout:        entry.HealthCheck.Timeout,
				Lazy:           entry.HealthCheck.Lazy,
				ExpectedStatus: entry.HealthCheck.ExpectedStatus,
				URLConfigured:  strings.TrimSpace(entry.HealthCheck.URL) != "",
			}
		}
	}
	return out
}
