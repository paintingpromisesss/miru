package server

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"miru/internal/urlpolicy"
)

// This is a bounded transport of opaque source bytes, not a second MRS decoder.
// Preview validation, decompression, indexing and pagination belong to the client.
const maxMRSTransferBytes int64 = 16 << 20

type mrsSelector struct {
	Provider string `json:"provider"`
	Catalog  string `json:"catalog"`
	Item     string `json:"item"`
	Source   string `json:"source"` // optional; "file" selects the configured file/cache
}

func (s *Server) handleMRSTransport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeError(w, http.StatusMethodNotAllowed, "POST only")
		return
	}
	if r.Context().Err() != nil {
		return
	}
	var sel mrsSelector
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields() // no direct URL/path or paging/filter options
	if err := decoder.Decode(&sel); err != nil {
		writeError(w, 400, "Invalid MRS source selector")
		return
	}
	sel.Provider, sel.Catalog, sel.Item, sel.Source = strings.TrimSpace(sel.Provider), strings.TrimSpace(sel.Catalog), strings.TrimSpace(sel.Item), strings.TrimSpace(sel.Source)
	if (sel.Provider == "" && (sel.Catalog == "" || sel.Item == "")) || (sel.Provider != "" && (sel.Catalog != "" || sel.Item != "")) || (sel.Source != "" && sel.Source != "file" && sel.Source != "remote") {
		writeError(w, 400, "Select one provider or catalog item and a supported source")
		return
	}
	select {
	case s.previewSlots <- struct{}{}:
		defer func() { <-s.previewSlots }()
	default:
		w.Header().Set("Retry-After", "1")
		writeError(w, 429, "Too many concurrent previews")
		return
	}
	var rawURL string
	var declared bool
	if sel.Provider != "" {
		p, err := s.previewRuleProvider(sel.Provider)
		if err != nil {
			writeError(w, 500, "Cannot read configuration")
			return
		}
		if p == nil {
			writeError(w, 404, "Unknown rule-provider selection")
			return
		}
		switch p.Type {
		case "inline":
			if sel.Source != "" {
				writeError(w, 400, "Inline provider has no file or remote source")
				return
			}
			writeError(w, 415, "Inline rules do not have an MRS file")
			return
		case "file":
			if sel.Source == "remote" {
				writeError(w, 400, "File provider has no remote source")
				return
			}
		case "http":
		default:
			writeError(w, 422, "Unsupported provider type")
			return
		}
		declared = p.ExplicitFormat && strings.EqualFold(p.Format, "mrs")
		if p.Type == "file" || sel.Source == "file" {
			s.streamMRSFile(w, r, p.Path, declared || hasMRSSuffix(p.Path))
			return
		}
		rawURL = p.URL
	} else {
		if sel.Source == "file" {
			writeError(w, 400, "Select a configured provider to read a local file")
			return
		}
		item, status, msg := s.resolveCatalogItem(sel.Catalog, sel.Item)
		if status != 0 {
			writeError(w, status, msg)
			return
		}
		declared = strings.EqualFold(item.Format, "mrs") || hasMRSSuffix(item.Path)
		rawURL = item.URL
	}
	s.streamMRSRemote(w, r, rawURL, declared)
}

func (s *Server) streamMRSFile(w http.ResponseWriter, r *http.Request, path string, declared bool) {
	key, err := s.ruleCacheKey(path)
	if err != nil {
		writeError(w, 404, "Rule-provider file is not available")
		return
	}
	f, info, err := s.openRegularRuleCache(key)
	if err != nil {
		writeError(w, 404, "Rule-provider file is not available")
		return
	}
	defer f.Close()
	// Reject a detected in-place writer before releasing the final advertised byte.
	unchanged := func() bool {
		now, err := f.Stat()
		return err == nil && now.Size() == info.Size() && now.ModTime().Equal(info.ModTime()) && sameChangeTime(now, info)
	}
	streamMRSBytes(w, r, f, info.Size(), declared, "local", unchanged)
}

func (s *Server) streamMRSRemote(w http.ResponseWriter, r *http.Request, rawURL string, declared bool) {
	if rawURL == "" {
		writeError(w, 404, "Selected source has no ruleset URL")
		return
	}
	target, err := urlpolicy.ParsePublic(rawURL)
	if err != nil {
		writeError(w, 400, "Invalid or disallowed ruleset URL")
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target.String(), nil)
	if err != nil {
		writeError(w, 400, "Invalid or disallowed ruleset URL")
		return
	}
	// Never forward admin credentials/cookies or reinterpret a content encoding as file bytes.
	req.Header.Set("User-Agent", "Miru/1.0")
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := s.previewHTTPClient().Do(req)
	if err != nil {
		if r.Context().Err() == nil {
			writeError(w, 502, "Failed to fetch ruleset from the selected source")
		}
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		writeError(w, 502, fmt.Sprintf("Remote server returned HTTP %d", resp.StatusCode))
		return
	}
	declared = declared || hasMRSSuffix(target.Path)
	if resp.Request != nil && resp.Request.URL != nil {
		declared = declared || hasMRSSuffix(resp.Request.URL.Path)
	}
	if enc := resp.Header.Get("Content-Encoding"); enc != "" && !strings.EqualFold(strings.TrimSpace(enc), "identity") {
		writeMRSFramingError(w, declared, "Ruleset server did not send an identity-encoded file")
		return
	}
	// A close-delimited HTTP/1.x response cannot distinguish a complete file
	// from a connection interruption. Chunked and HTTP/2+ have an explicit end.
	if resp.ContentLength < 0 && resp.ProtoMajor < 2 && !slices.Contains(resp.TransferEncoding, "chunked") {
		writeMRSFramingError(w, declared, "Ruleset server did not provide a length or a framed response")
		return
	}
	streamMRSBytes(w, r, resp.Body, resp.ContentLength, declared, "remote", nil)
}

// Older/non-MRS sources can use a transfer framing that the raw endpoint
// rejects. A client can retry through the legacy API only with the no-mrs
// guard; the same source must never make that path decode MRS on the router.
func writeMRSFramingError(w http.ResponseWriter, declaredMRS bool, message string) {
	if declaredMRS {
		writeError(w, http.StatusBadGateway, message+"; choose a cached file or open the original .mrs locally")
		return
	}
	writeJSON(w, http.StatusBadGateway, map[string]string{"error": message, "code": "raw_framing_unsupported"})
}

func streamMRSBytes(w http.ResponseWriter, r *http.Request, src io.Reader, length int64, declared bool, origin string, unchanged func() bool) {
	if r.Context().Err() != nil {
		return
	}
	if length > maxMRSTransferBytes {
		writeError(w, 413, "MRS source exceeds the 16 MiB transfer limit")
		return
	}
	rd := bufio.NewReaderSize(src, 512)
	head, err := rd.Peek(4)
	if err != nil && err != io.EOF || length >= 0 && int64(len(head)) != min(length, 4) {
		writeError(w, 502, "Incomplete ruleset source")
		return
	}
	if !isPreviewBinary(head) {
		if declared {
			writeError(w, 422, "Selected MRS source is invalid")
			return
		}
		writeError(w, 415, "Selected source is not MRS")
		return
	}
	if r.Context().Err() != nil {
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", `attachment; filename="miru-rules.mrs"`)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Miru-MRS-Source", origin)
	limit := maxMRSTransferBytes
	if length >= 0 {
		limit = length
		h.Set("Content-Length", strconv.FormatInt(length, 10))
	}
	w.WriteHeader(http.StatusOK)

	// Never release the final advertised/allowed byte until the source has
	// reached a genuine EOF and passed its identity check. After a response
	// starts, only aborting the HTTP stream can signal an error reliably.
	n, err := io.Copy(w, io.LimitReader(rd, limit-1))
	if err != nil {
		panic(http.ErrAbortHandler)
	}
	// Peek preserves the *source's* EOF. io.ReadFull would turn a genuine
	// one-byte final read and a broken upstream frame into the same short read.
	tail, err := rd.Peek(2)
	if err != io.EOF || len(tail) > 1 || (length >= 0 && n+int64(len(tail)) != length) || (unchanged != nil && !unchanged()) || r.Context().Err() != nil {
		panic(http.ErrAbortHandler)
	}
	if len(tail) == 1 {
		if _, err = w.Write(tail); err != nil {
			panic(http.ErrAbortHandler)
		}
	}
}
