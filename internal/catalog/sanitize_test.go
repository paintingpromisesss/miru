package catalog

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type errorTransport func(*http.Request) (*http.Response, error)

func (f errorTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCatalogErrorsDoNotExposeUpstreamData(t *testing.T) {
	const secret = "catalog-dummy-secret"
	for name, transport := range map[string]http.RoundTripper{
		"status body": errorTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusForbidden, Body: io.NopCloser(strings.NewReader(`{"message":"` + secret + `"}`))}, nil
		}),
		"network error": errorTransport(func(*http.Request) (*http.Response, error) {
			return nil, &urlError{msg: secret}
		}),
	} {
		t.Run(name, func(t *testing.T) {
			cat := NewCatalog("fixture/catalog", "main", "", time.Hour, "")
			cat.SetTransportForTest(transport)
			if err := cat.Refresh(t.Context()); err == nil || strings.Contains(err.Error(), secret) {
				t.Fatalf("refresh error exposed upstream data: %v", err)
			}
		})
	}
}

type urlError struct{ msg string }

func (e *urlError) Error() string { return e.msg }
