package web

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMRSAssets(t *testing.T) {
	mux := http.NewServeMux()
	RegisterMRSAssets(mux)
	request := func(method, path, encoding, etag string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Accept-Encoding", encoding)
		req.Header.Set("If-None-Match", etag)
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res
	}
	const wasm = "/assets/mrs/decoder.wasm"
	res := request(http.MethodGet, wasm, "br, gzip", "")
	if res.Code != 200 || res.Header().Get("Content-Encoding") != "gzip" || res.Header().Get("Content-Type") != "application/wasm" || res.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatalf("unexpected wasm response: %d %v", res.Code, res.Header())
	}
	etag := res.Header().Get("ETag")
	if etag == "" {
		t.Fatal("missing validator")
	}
	r, err := gzip.NewReader(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(r)
	_ = r.Close()
	if err != nil || !bytes.HasPrefix(raw, []byte{0, 'a', 's', 'm', 1, 0, 0, 0}) {
		t.Fatal("invalid compressed WASM")
	}
	res = request(http.MethodGet, wasm, "gzip", etag)
	if res.Code != 304 || res.Body.Len() != 0 {
		t.Fatal("conditional download was not reused")
	}
	res = request(http.MethodGet, wasm, "gzip;q=0", "")
	if res.Code != 200 || res.Header().Get("Content-Encoding") != "" || !bytes.Equal(raw, res.Body.Bytes()) {
		t.Fatal("identity client did not get matching uncompressed WASM")
	}
	if res := request(http.MethodHead, wasm, "gzip", ""); res.Code != 200 || res.Body.Len() != 0 {
		t.Fatal("HEAD not supported")
	}
	if res := request(http.MethodGet, "/assets/mrs/worker.js", "", ""); res.Code != 200 || res.Header().Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Fatal("worker script not served")
	}
	if res := request(http.MethodGet, "/assets/mrs/go-LICENSE", "", ""); res.Code != 404 {
		t.Fatal("only fixed browser asset paths should be served")
	}
}
