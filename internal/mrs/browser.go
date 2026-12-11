package mrs

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"unicode/utf8"
)

// BrowserInputLimit is also checked in JS before copying into WebAssembly.
const BrowserInputLimit = 16 << 20
const browserPageLimit = 500
const exportChunkSize = 64 << 10

// These larger limits are opt-in: none apply to the existing native decoders.
var browserLimits = decodeLimits{wire: 32 << 20, window: 24 << 20, labels: 24 << 20, rules: 2_000_000, expanded: 64 << 20, includeNewline: true}
var errEndPage = errors.New("page complete")
var errPageArgs = errors.New("invalid search or page bounds")

// BrowserView holds a validated, immutable compact trie or IP range table. It
// does not retain one Go string per row or decompress again for another query.
type BrowserView struct {
	set   *compactSet
	count int
}

// OpenBrowserMRS validates the entire snapshot before exposing any rows. Raw
// inputs are cloned because their tables would otherwise alias caller memory.
func OpenBrowserMRS(ctx context.Context, data []byte) (*BrowserView, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(data) > BrowserInputLimit {
		return nil, errors.New("MRS exceeds 16 MiB browser input limit")
	}
	if bytes.HasPrefix(data, MagicBytes[:3]) {
		data = bytes.Clone(data)
	}
	set, err := parseMRS(ctx, data, true, browserLimits)
	if err != nil {
		return nil, err
	}
	sink := ruleSink{ctx: ctx}
	if err = set.walk(&sink); err != nil {
		return nil, err
	}
	return &BrowserView{set: set, count: sink.count}, nil
}

func (v *BrowserView) Type() RuleType { return v.set.kind }
func (v *BrowserView) Count() int     { return v.count }

type BrowserPage struct {
	Type                          RuleType
	Count, Matched, Offset, Limit int
	Rules                         []string
}

// Page uses the same Unicode lowercasing and literal substring rules as HTTP
// preview. Only selected strings are copied out of the traversal's scratch.
func (v *BrowserView) Page(ctx context.Context, search string, offset, limit int) (BrowserPage, error) {
	if err := ctx.Err(); err != nil {
		return BrowserPage{}, err
	}
	if offset < 0 || limit < 0 || len(search) > 256 {
		return BrowserPage{}, errPageArgs
	}
	if limit == 0 || limit > browserPageLimit {
		limit = browserPageLimit
	}
	query := strings.ToLower(strings.TrimSpace(search))
	out := BrowserPage{Type: v.Type(), Count: v.count, Offset: offset, Limit: limit, Rules: make([]string, 0, min(limit, 32))}
	if query == "" && offset >= v.count {
		out.Matched = v.count
		return out, nil
	}
	matches := 0
	sink := ruleSink{ctx: ctx, borrowed: func(row []byte) error {
		if query != "" && !containsLower(row, query) {
			return nil
		}
		if matches >= offset && len(out.Rules) < limit {
			out.Rules = append(out.Rules, string(row))
		}
		matches++
		// Open already validated the rest and counted it; an unfiltered first
		// page on a million-rule set need not walk all million rules again.
		if query == "" && len(out.Rules) == limit {
			return errEndPage
		}
		return nil
	}}
	if err := v.set.walk(&sink); err != nil && err != errEndPage {
		return BrowserPage{}, err
	}
	if query == "" {
		out.Matched = v.count
	} else {
		out.Matched = matches
	}
	return out, nil
}

func containsLower(row []byte, lower string) bool {
	for _, c := range row {
		if c >= utf8.RuneSelf || (c >= 'A' && c <= 'Z') {
			return strings.Contains(strings.ToLower(string(row)), lower)
		}
	}
	return bytes.Contains(row, []byte(lower))
}

// Export emits complete LF-terminated rules in the same order as Page. A
// chunk is borrowed until the next call; the receiver may copy or transfer
// it. Visitor errors stop output immediately; no complete text is retained.
func (v *BrowserView) Export(ctx context.Context, send func([]byte) error) error {
	if send == nil {
		return errors.New("missing export receiver")
	}
	chunk := make([]byte, 0, exportChunkSize)
	sink := ruleSink{ctx: ctx, borrowed: func(row []byte) error {
		if len(row)+1 > exportChunkSize {
			return errors.New("rule exceeds export chunk limit")
		}
		if len(chunk)+len(row)+1 > cap(chunk) {
			if err := send(chunk); err != nil {
				return err
			}
			chunk = chunk[:0]
		}
		chunk = append(chunk, row...)
		chunk = append(chunk, '\n')
		return nil
	}}
	if err := v.set.walk(&sink); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(chunk) != 0 {
		return send(chunk)
	}
	return nil
}
