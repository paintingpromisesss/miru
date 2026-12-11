package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
	"miru/internal/mrs"
)

const (
	maxPreviewPage         = 500
	maxYAMLPreviewBytes    = 2 << 20
	maxDecodedPreviewBytes = 24 << 20
	maxPreviewRows         = 200000
	maxPreviewRowBytes     = 64 << 10
)

type previewSource struct {
	data                          []byte
	rows                          []string // immutable published inline payload (no file or URL)
	name, origin, binding, format string
	declaredMRS                   bool
}

func (src previewSource) version(req RulePreviewRequest) string {
	h := sha256.New()
	for _, s := range []string{"preview-v1", req.Catalog, req.Item, req.Provider, src.name, src.origin, src.binding, src.format} {
		fmt.Fprintf(h, "%d:", len(s))
		io.WriteString(h, s)
	}
	if src.declaredMRS {
		h.Write([]byte{1})
	} else {
		h.Write([]byte{0})
	}
	h.Write(src.data)
	for _, row := range src.rows {
		fmt.Fprintf(h, "%d:", len(row))
		io.WriteString(h, row)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func serveRulesetResult(w http.ResponseWriter, r *http.Request, req RulePreviewRequest, src previewSource, export bool) {
	ctx := r.Context()
	if ctx.Err() != nil {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	// The browser uses this only for its text/inline fallback. The selected
	// file/remote source may have become MRS since the preceding type probe.
	if r.Header.Get("X-Miru-Preview-Client") == "no-mrs" && (src.declaredMRS || isPreviewBinary(src.data)) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Source is now MRS; reopen the preview to process it on this device", "code": "source_changed"})
		return
	}
	version := src.version(req)
	if req.Version != "" && req.Version != version {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Ruleset source changed; reopen the preview", "code": "source_changed"})
		return
	}

	if export {
		// Validate all input and expansion limits on immutable bytes before the
		// first successful response. Never put a JSON error into a text download.
		if _, _, err := src.visit(ctx, nil); err != nil {
			if ctx.Err() == nil {
				writeError(w, http.StatusUnprocessableEntity, "Invalid ruleset or decoding limit exceeded")
			}
			return
		}
		if ctx.Err() != nil {
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="miru-rules.txt"`)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		buf := bufio.NewWriterSize(w, 16<<10)
		_, _, err := src.visit(ctx, func(rule string) error {
			if _, err := buf.WriteString(rule); err != nil {
				return err
			}
			return buf.WriteByte('\n')
		})
		if err == nil && ctx.Err() == nil {
			_ = buf.Flush()
		}
		return
	}

	limit := req.Limit
	if limit == 0 || limit > maxPreviewPage {
		limit = maxPreviewPage
	}
	rules := make([]string, 0, min(limit, 32))
	term := strings.ToLower(strings.TrimSpace(req.Search))
	matched := 0
	kind, count, err := src.visit(ctx, func(rule string) error {
		if term != "" && !strings.Contains(strings.ToLower(rule), term) {
			return nil
		}
		if matched >= req.Offset && len(rules) < limit {
			rules = append(rules, rule)
		}
		matched++
		return nil
	})
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "Invalid ruleset or decoding limit exceeded")
		return
	}
	writeJSON(w, http.StatusOK, RulePreviewResponse{Name: src.name, Source: src.origin, Type: string(kind), Count: count, Rules: rules, Matched: matched, Offset: req.Offset, Limit: limit, Version: version})
}

var errPreviewBudget = errors.New("ruleset exceeds decoding limits")
var errPreviewYAML = errors.New("invalid ruleset YAML payload")

func (src previewSource) visit(ctx context.Context, visit func(string) error) (mrs.RuleType, int, error) {
	if err := ctx.Err(); err != nil {
		return "", 0, err
	}
	if len(src.data) > maxPreviewBytes {
		return "", 0, errPreviewBudget
	}
	count, size := 0, 0
	emit := func(s string) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		if len(s) > maxPreviewRowBytes || size+len(s)+1 > maxDecodedPreviewBytes || count >= maxPreviewRows {
			return errPreviewBudget
		}
		count++
		size += len(s) + 1
		if visit != nil {
			return visit(s)
		}
		return nil
	}
	if src.format == "inline" {
		for _, row := range src.rows {
			if err := emit(row); err != nil {
				return "", 0, err
			}
		}
		return mrs.TypeClassical, count, nil
	}
	if src.declaredMRS || isPreviewBinary(src.data) {
		kind, _, err := mrs.VisitMRS(ctx, src.data, emit)
		return kind, count, err
	}
	if !utf8.Valid(src.data) || bytes.IndexByte(src.data, 0) >= 0 {
		return "", 0, errors.New("invalid ruleset text")
	}
	if src.format == "yaml" || looksLikePayload(src.data) {
		if len(src.data) > maxYAMLPreviewBytes {
			return "", 0, errPreviewBudget
		}
		// yaml.v3 builds a bounded syntax tree, not an expanded []string. Only
		// payload scalars (including scalar aliases) are visited. The aggregate
		// decoded budget applies even when many aliases point to the same scalar.
		n, e := readPayload(ctx, src.data)
		if e != nil {
			return "", 0, e
		}
		if n != nil {
			if len(n.Content) > maxPreviewRows {
				return "", 0, errPreviewBudget
			}
			for _, v := range n.Content {
				if v.Kind == yaml.AliasNode {
					v = v.Alias
				}
				if v == nil || v.Kind != yaml.ScalarNode {
					return "", 0, errPreviewYAML
				}
				if err := emit(v.Value); err != nil {
					return "", 0, err
				}
			}
			return mrs.TypeClassical, count, nil
		}
		if src.format == "yaml" {
			return "", 0, errPreviewYAML
		}
	}
	for rest := src.data; len(rest) != 0; {
		if err := ctx.Err(); err != nil {
			return "", 0, err
		}
		line, tail, _ := bytes.Cut(rest, []byte{'\n'})
		rest = tail
		line = bytes.TrimSpace(line)
		if len(line) == 0 || line[0] == '#' || bytes.HasPrefix(line, []byte("//")) {
			continue
		}
		if len(line) > maxPreviewRowBytes {
			return "", 0, errPreviewBudget
		}
		if err := emit(string(line)); err != nil {
			return "", 0, err
		}
	}
	return mrs.TypeClassical, count, nil
}

func isPreviewBinary(b []byte) bool {
	if bytes.HasPrefix(b, []byte{0x28, 0xb5, 0x2f, 0xfd}) {
		return true
	}
	return len(b) >= 4 && bytes.HasPrefix(b, []byte("MRS")) && b[3] < 32 && !bytes.ContainsRune([]byte("\t\r\n"), rune(b[3]))
}

func looksLikePayload(b []byte) bool {
	// Metadata can precede payload in a YAML mapping. Only consider a named
	// payload key; a text list containing a domain with the word is not YAML.
	for len(b) > 0 {
		line, tail, _ := bytes.Cut(b, []byte{'\n'})
		b = tail
		line = bytes.TrimSpace(line)
		if bytes.HasPrefix(line, []byte("payload:")) || bytes.HasPrefix(line, []byte("'payload':")) || bytes.HasPrefix(line, []byte(`"payload":`)) || len(line) > 0 && line[0] == '{' && bytes.Contains(line, []byte("payload")) {
			return true
		}
	}
	return false
}

type previewReader struct {
	ctx context.Context
	r   *bytes.Reader
}

func (r previewReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

func readPayload(ctx context.Context, data []byte) (*yaml.Node, error) {
	d := yaml.NewDecoder(previewReader{ctx, bytes.NewReader(data)})
	var root yaml.Node
	if err := d.Decode(&root); err != nil {
		if err == io.EOF {
			return nil, nil
		}
		return nil, errPreviewYAML
	}
	if len(root.Content) == 0 {
		return nil, nil
	}
	m := root.Content[0]
	if m.Kind != yaml.MappingNode {
		return nil, nil
	}
	var payload *yaml.Node
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value != "payload" {
			continue
		}
		if payload != nil {
			return nil, errPreviewYAML
		}
		payload = m.Content[i+1]
		if payload.Kind != yaml.SequenceNode {
			return nil, errPreviewYAML
		}
	}
	var extra yaml.Node
	if err := d.Decode(&extra); err != io.EOF {
		return nil, errPreviewYAML
	}
	return payload, nil
}
