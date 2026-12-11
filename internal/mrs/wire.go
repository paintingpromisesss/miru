package mrs

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// wire is a cursor over bounded, fully decompressed bytes. Table lengths are
// checked against bytes actually present before allocating indices or output.
type wire []byte

func (w *wire) take(n int) ([]byte, error) {
	if n < 0 || n > len(*w) {
		return nil, io.ErrUnexpectedEOF
	}
	data := (*w)[:n]
	*w = (*w)[n:]
	return data, nil
}
func (w *wire) u64() (uint64, error) {
	p, err := w.take(8)
	if err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint64(p), nil
}
func (w *wire) table(width, max int) ([]byte, error) {
	n, err := w.u64()
	if err != nil {
		return nil, err
	}
	if n > uint64(max) || n > uint64(len(*w)/width) {
		return nil, errors.New("invalid or incomplete MRS table")
	}
	return w.take(int(n) * width)
}
func rawWire(ctx context.Context, data []byte, allowRaw bool, lim decodeLimits) (wire, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if allowRaw && bytes.HasPrefix(data, MagicBytes[:3]) {
		if len(data) > lim.wire {
			return nil, errors.New("MRS wire size exceeds preview limit")
		}
		return data, nil
	}
	var frame zstd.Header
	if err := frame.Decode(data); err != nil {
		return nil, fmt.Errorf("read zstd frame: %w", err)
	}
	if frame.HasFCS && frame.FrameContentSize > uint64(lim.wire) {
		return nil, errors.New("MRS wire size exceeds preview limit")
	}
	dec, err := zstd.NewReader(bytes.NewReader(data), zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true), zstd.WithDecodeBuffersBelow(0), zstd.WithDecoderMaxMemory(uint64(lim.window)), zstd.WithDecoderMaxWindow(uint64(lim.window)))
	if err != nil {
		return nil, err
	}
	defer dec.Close()
	// A forged content length alone must not trigger a frame-sized allocation.
	// Only speculate up to 64 KiB, then grow as decoded bytes actually arrive.
	capHint := 0
	if frame.HasFCS {
		capHint = int(min(frame.FrameContentSize, 64<<10))
	}
	var out []byte
	var chunk [32 << 10]byte
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, readErr := dec.Read(chunk[:])
		if n > lim.wire-len(out) {
			return nil, errors.New("MRS wire size exceeds preview limit")
		}
		if need := len(out) + n; need > cap(out) {
			// Once a block has decoded, the declared size still takes effect only
			// gradually; limited growth prevents over-reserving on truncated input.
			size := min(lim.wire, max(need, capHint, 2*cap(out)))
			tmp := make([]byte, len(out), size)
			copy(tmp, out)
			out = tmp
		}
		out = append(out, chunk[:n]...)
		if readErr == io.EOF {
			return out, nil
		}
		if readErr != nil {
			return nil, fmt.Errorf("decode zstd: %w", readErr)
		}
	}
}

type ruleSink struct {
	ctx          context.Context
	visit        func(string) error
	borrowed     func([]byte) error // valid only until the callback returns
	limits       *decodeLimits
	collect      bool
	rules        []string
	count, bytes int
	slab         strings.Builder
	slabHint     int
}

func (s *ruleSink) reserve(n int) {
	if !s.collect {
		return
	}
	s.rules = make([]string, 0, n)
	s.slabHint = min(16<<10, max(128, n*24))
}
func (s *ruleSink) emit(p []byte) error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	lim := s.limits
	if lim == nil {
		lim = &nativeLimits
	}
	size := len(p)
	if lim.includeNewline {
		size++
	}
	if s.count >= lim.rules || size > lim.expanded-s.bytes {
		return errors.New("expanded MRS exceeds preview limit")
	}
	s.count++
	s.bytes += size
	if s.collect {
		if len(p) > s.slab.Cap()-s.slab.Len() {
			s.slab.Reset()
			s.slab.Grow(max(s.slabHint, len(p)))
		}
		start := s.slab.Len()
		s.slab.Write(p)
		s.rules = append(s.rules, s.slab.String()[start:])
	} else if s.borrowed != nil {
		return s.borrowed(p)
	} else if s.visit != nil {
		return s.visit(string(p))
	}
	return nil
}
func collectMRS(data []byte, allowRaw bool) (*DecodedRuleSet, error) {
	sink := ruleSink{ctx: context.Background(), collect: true}
	kind, declared, err := walkMRS(sink.ctx, data, allowRaw, &sink)
	if err != nil {
		return nil, err
	}
	if kind == TypeDomain {
		slices.Sort(sink.rules)
	}
	return &DecodedRuleSet{Type: kind, Count: declared, Rules: sink.rules}, nil
}

// Limits for the existing native/materializing APIs remain independent of the browser.
type decodeLimits struct {
	wire, window, labels, rules, expanded int
	includeNewline                        bool
}

var nativeLimits = decodeLimits{wire: maxPreviewMemory, window: maxPreviewMemory, labels: maxPreviewMemory / 8, rules: maxPreviewRules, expanded: maxPreviewMemory}

type compactSet struct {
	kind     RuleType
	declared int
	domains  *domainSet
	ranges   []byte
	limits   decodeLimits
}

func parseMRS(ctx context.Context, data []byte, allowRaw bool, lim decodeLimits) (*compactSet, error) {
	w, err := rawWire(ctx, data, allowRaw, lim)
	if err != nil {
		return nil, err
	}
	header, err := w.take(5)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(header[:3], MagicBytes[:3]) {
		return nil, ErrInvalidMagic
	}
	if header[3] != MagicBytes[3] {
		return nil, ErrInvalidVersion
	}
	count, err := w.u64()
	if err != nil {
		return nil, err
	}
	if count > uint64(lim.rules) {
		return nil, errors.New("MRS count exceeds preview limit")
	}
	if _, err = w.table(1, lim.wire); err != nil {
		return nil, err
	}
	version, err := w.take(1)
	if err != nil {
		return nil, err
	}
	if version[0] != 1 {
		return nil, ErrInvalidVersion
	}
	ds := &compactSet{declared: int(count), limits: lim}
	switch header[4] {
	case 0:
		ds.kind = TypeDomain
		ds.domains, err = readDomainSet(ctx, &w, lim)
	case 1:
		ds.kind = TypeIPCIDR
		ds.ranges, err = w.table(32, lim.rules)
		if err == nil && len(ds.ranges) == 0 {
			err = errors.New("empty MRS IP range table")
		}
	default:
		return nil, fmt.Errorf("%w: %d", ErrInvalidBehavior, header[4])
	}
	if err != nil {
		return nil, err
	}
	if len(w) != 0 {
		return nil, errors.New("unexpected trailing MRS data")
	}
	return ds, ctx.Err()
}

func (d *compactSet) walk(sink *ruleSink) error {
	if err := sink.ctx.Err(); err != nil {
		return err
	}
	sink.limits = &d.limits
	if d.kind == TypeIPCIDR {
		return walkIPRanges(d.ranges, sink)
	}
	return d.domains.walk(sink)
}

func walkMRS(ctx context.Context, data []byte, allowRaw bool, sink *ruleSink) (RuleType, int, error) {
	ds, err := parseMRS(ctx, data, allowRaw, nativeLimits)
	if err != nil {
		return "", 0, err
	}
	if err = ds.walk(sink); err != nil {
		return "", 0, err
	}
	return ds.kind, ds.declared, ctx.Err()
}
