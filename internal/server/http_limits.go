package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

const maxAPIRequestBytes = 1 << 20
const DefaultPreviewConcurrency = 2
const MaxPreviewConcurrency = 32

// Validate the full entity, including trailing whitespace and a second JSON
// value, before acquiring the writer lock or starting request-owned work.
func boundedAPI(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w = headResponse{w}
		}
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			if r.Body != nil && r.Body != http.NoBody {
				// For a declared oversize entity, a client using Expect can receive
				// the rejection without uploading. Otherwise consume at most limit+1
				// so a normal client writing the request can read the 413 response.
				if r.ContentLength > maxAPIRequestBytes && r.Header.Get("Expect") == "100-continue" {
					writeError(w, http.StatusRequestEntityTooLarge, "Request exceeds 1 MiB")
					return
				}
				body := http.MaxBytesReader(w, r.Body, maxAPIRequestBytes)
				defer body.Close()
				raw, err := io.ReadAll(body)
				var tooLarge *http.MaxBytesError
				if errors.As(err, &tooLarge) {
					writeError(w, http.StatusRequestEntityTooLarge, "Request exceeds 1 MiB")
					return
				}
				if err != nil {
					writeError(w, http.StatusBadRequest, "Cannot read request body")
					return
				}
				trimmed := bytes.TrimSpace(raw)
				if len(raw) > 0 && (len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(raw)) {
					writeError(w, http.StatusBadRequest, "Expected one JSON object")
					return
				}
				r.Body = io.NopCloser(bytes.NewReader(raw))
			}
		}
		next.ServeHTTP(w, r)
	})
}

type headResponse struct{ http.ResponseWriter }

func (w headResponse) Write(p []byte) (int, error) { return len(p), nil }
