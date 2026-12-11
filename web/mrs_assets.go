package web

import (
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

type mrsAsset struct {
	name       string
	mime       string
	compressed bool
}

// RegisterMRSAssets serves fixed paths through the same admin middleware as
// the UI. Embedded files are opened and streamed, not copied into a Go slice.
func RegisterMRSAssets(mux *http.ServeMux) {
	assets := map[string]mrsAsset{
		"worker.js":    {"worker.js", "text/javascript; charset=utf-8", false},
		"wasm_exec.js": {"wasm_exec.js", "text/javascript; charset=utf-8", false},
		"decoder.wasm": {"decoder.wasm.gz", "application/wasm", true},
	}
	for route, asset := range assets {
		hash := sync.OnceValue(func() string {
			f, err := Files.Open("mrs-assets/" + asset.name)
			if err != nil {
				return ""
			}
			defer f.Close()
			h := sha256.New()
			if _, err := io.Copy(h, f); err != nil {
				return ""
			}
			return fmt.Sprintf("%x", h.Sum(nil))
		})
		mux.HandleFunc("/assets/mrs/"+route, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.Header().Set("Allow", "GET, HEAD")
				http.Error(w, "GET or HEAD only", http.StatusMethodNotAllowed)
				return
			}
			f, err := Files.Open("mrs-assets/" + asset.name)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			defer f.Close()
			w.Header().Set("Content-Type", asset.mime)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "private, no-cache")
			tag := hash()
			if asset.compressed {
				w.Header().Set("Vary", "Accept-Encoding")
				if !acceptsAssetGzip(r.Header.Get("Accept-Encoding")) {
					// Fallback for non-browser clients that don't negotiate
					// gzip. Stream only; the worker normally takes gzip.
					reader, err := gzip.NewReader(f)
					if err != nil {
						http.Error(w, "Invalid bundled decoder", http.StatusInternalServerError)
						return
					}
					defer reader.Close()
					tag += "-identity"
					w.Header().Set("ETag", `"`+tag+`"`)
					if r.Header.Get("If-None-Match") == `"`+tag+`"` {
						w.WriteHeader(http.StatusNotModified)
						return
					}
					if r.Method == http.MethodGet {
						if _, err := io.Copy(w, reader); err != nil {
							panic(http.ErrAbortHandler)
						}
					}
					return
				}
				w.Header().Set("Content-Encoding", "gzip")
			}
			w.Header().Set("ETag", `"`+tag+`"`)
			http.ServeContent(w, r, route, time.Time{}, f.(io.ReadSeeker))
		})
	}
}

func acceptsAssetGzip(value string) bool {
	for entry := range strings.SplitSeq(value, ",") {
		name, opts, _ := strings.Cut(strings.TrimSpace(entry), ";")
		if !strings.EqualFold(name, "gzip") {
			continue
		}
		if _, q, found := strings.Cut(strings.TrimSpace(opts), "q="); found && strings.Trim(q, "0. ") == "" {
			return false
		}
		return true
	}
	return false
}
