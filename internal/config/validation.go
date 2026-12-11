package config

import (
	"fmt"
	"strconv"
	"strings"

	"miru/internal/urlpolicy"

	"github.com/dlclark/regexp2"
)

// ValidateProviderName applies the shared name rules for both provider kinds.
func ValidateProviderName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("provider name cannot be empty")
	}
	if strings.ContainsAny(name, "/\\\x00\r\n") {
		return fmt.Errorf("provider name contains invalid path characters")
	}
	return nil
}

// ValidateExpectedStatus accepts a single status code, slash-separated codes,
// or inclusive ranges such as 200-299. An empty value means "clear".
func ValidateExpectedStatus(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	for _, part := range strings.Split(value, "/") {
		if strings.Contains(part, "-") {
			bounds := strings.Split(part, "-")
			if len(bounds) != 2 {
				return expectedStatusError(value)
			}
			low, err := parseStatusCode(bounds[0])
			if err != nil {
				return expectedStatusError(value)
			}
			high, err := parseStatusCode(bounds[1])
			if err != nil || low > high {
				return expectedStatusError(value)
			}
			continue
		}
		if _, err := parseStatusCode(part); err != nil {
			return expectedStatusError(value)
		}
	}
	return nil
}

func expectedStatusError(value string) error {
	return fmt.Errorf("invalid expected_status %q: use a code (204), slash-separated codes (200/204), or an inclusive range (200-299)", value)
}

func parseStatusCode(value string) (int, error) {
	if value == "" {
		return 0, fmt.Errorf("empty status code")
	}
	if len(value) > 1 && value[0] == '0' {
		return 0, fmt.Errorf("leading zero")
	}
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return 0, fmt.Errorf("not a number")
		}
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 100 || n > 599 {
		return 0, fmt.Errorf("status code out of range")
	}
	return n, nil
}

// Mihomo v1.19.32's groupbase and provider parser both compile each
// backtick-separated segment with regexp2.None. Compile only; never run it.
func validateMihomoFilter(field, value string) error {
	if value == "" {
		return nil
	}
	segment := 0
	for pattern := range strings.SplitSeq(value, "`") {
		segment++
		if _, err := regexp2.Compile(pattern, regexp2.None); err != nil {
			return fmt.Errorf("invalid %s regex in segment %d", field, segment)
		}
	}
	return nil
}

// ValidateProxyProvider checks a complete proxy-provider record, including
// values merged from an existing record for PUT.
func ValidateProxyProvider(entry ProxyProviderEntry) error {
	if err := ValidateProviderName(entry.Name); err != nil {
		return err
	}
	entryType := entry.Type
	if entryType == "" {
		entryType = "http"
	}
	switch entryType {
	case "http", "file":
	default:
		return fmt.Errorf("proxy-provider type must be http or file")
	}
	if entryType == "http" && strings.TrimSpace(entry.URL) == "" {
		return fmt.Errorf("proxy-provider URL is required for type http")
	}
	if entryType == "http" {
		if _, err := urlpolicy.ParsePublic(entry.URL); err != nil {
			return fmt.Errorf("proxy-provider URL %s", err)
		}
	}
	if entry.Interval < 0 {
		return fmt.Errorf("proxy-provider interval cannot be negative")
	}
	if err := validateMihomoFilter("filter", entry.Filter); err != nil {
		return err
	}
	if err := validateMihomoFilter("exclude-filter", entry.ExcludeFilter); err != nil {
		return err
	}
	if entry.HealthCheck != nil {
		if err := ValidateExpectedStatus(entry.HealthCheck.ExpectedStatus); err != nil {
			return err
		}
		if entry.HealthCheck.Enable && strings.TrimSpace(entry.HealthCheck.URL) != "" {
			if _, err := urlpolicy.ParsePublic(entry.HealthCheck.URL); err != nil {
				return fmt.Errorf("proxy-provider health-check URL %s", err)
			}
		}
	}
	return nil
}

// ValidateRuleProvider checks a complete rule-provider record, including
// values merged from an existing record for PUT.
func ValidateRuleProvider(entry RuleProviderEntry) error {
	if err := ValidateProviderName(entry.Name); err != nil {
		return err
	}
	entryType := entry.Type
	if entryType == "" {
		entryType = "http"
	}
	switch entryType {
	case "http", "file":
	default:
		return fmt.Errorf("rule-provider type must be http or file")
	}
	behavior := entry.Behavior
	if behavior == "" {
		behavior = "domain"
	}
	switch behavior {
	case "domain", "ipcidr", "classical":
	default:
		return fmt.Errorf("rule-provider behavior must be domain, ipcidr, or classical")
	}
	format := entry.Format
	if format == "" {
		format = "mrs"
	}
	switch format {
	case "mrs", "text", "yaml":
	default:
		return fmt.Errorf("rule-provider format must be mrs, text, or yaml")
	}
	if behavior == "classical" && format == "mrs" {
		return fmt.Errorf("MRS does not support classical rules")
	}
	if entryType == "http" && strings.TrimSpace(entry.URL) == "" {
		return fmt.Errorf("rule-provider URL is required for type http")
	}
	if entryType == "http" {
		if _, err := urlpolicy.ParsePublic(entry.URL); err != nil {
			return fmt.Errorf("rule-provider URL %s", err)
		}
	}
	if entry.Interval < 0 {
		return fmt.Errorf("rule-provider interval cannot be negative")
	}
	return nil
}
