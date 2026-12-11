package mrs

import (
	"encoding/binary"
	"errors"
	"math/bits"
	"unicode/utf8"

	"github.com/openacid/low/bitmap"
)

const maxDomainDepth = 512

var errDomainTrie = errors.New("invalid or oversized domain trie")

type domainSet struct {
	leaves, ends   []uint64
	labels         []byte
	ranks, selects []int32
}

// words converts one complete wire table, not a separate read/allocation for
// each u64. LOUDS uses low-bit-first words stored in network byte order.
func words(src []byte, nBits int) ([]uint64, error) {
	n := (nBits + 63) / 64
	if len(src)/8 < n {
		return nil, errDomainTrie
	}
	out := make([]uint64, n)
	for i := range out {
		out[i] = binary.BigEndian.Uint64(src[i*8:])
	}
	if rem := nBits % 64; rem != 0 {
		out[n-1] &= (uint64(1) << rem) - 1
	}
	return out, nil
}
func ones(words []uint64) int {
	n := 0
	for _, w := range words {
		n += bits.OnesCount64(w)
	}
	return n
}
func (ds *domainSet) leaf(i int) bool { return ds.leaves[i>>6]&(uint64(1)<<(i&63)) != 0 }

// childRange converts two consecutive LOUDS separators to indices into labels.
// Each edge's target is its one-based ordinal. The caller has already checked
// that there is exactly one separator per node, so select's indices are valid.
func (ds *domainSet) childRange(node int) (int, int, error) {
	var lo, hi int32
	if node == 0 {
		hi, _ = bitmap.Select32R64(ds.ends, ds.selects, ds.ranks, 0)
	} else {
		lo, hi = bitmap.Select32R64(ds.ends, ds.selects, ds.ranks, int32(node-1))
		lo++
	}
	start, end := int(lo)-node, int(hi)-node
	if start < 0 || start > end || end > len(ds.labels) || (start < end && start+1 <= node) {
		return 0, 0, errDomainTrie
	}
	return start, end, nil
}
func (ds *domainSet) hasSuffixTwin(start, end int) (bool, error) {
	for i := start; i < end; i++ {
		if ds.labels[i] == '.' {
			a, b, err := ds.childRange(i + 1)
			if err != nil {
				return false, err
			}
			for j := a; j < b; j++ {
				if ds.labels[j] == '+' && ds.leaf(j+1) {
					return true, nil
				}
			}
		}
	}
	return false, nil
}

type domainWalk struct {
	ds   *domainSet
	sink *ruleSink
	seen int
	path [maxDomainDepth]byte
	key  [maxDomainDepth * utf8.UTFMax]byte
}

func (w *domainWalk) node(id, depth int) error {
	if depth > len(w.path) {
		return errDomainTrie
	}
	w.seen++
	if w.seen&255 == 0 {
		if err := w.sink.ctx.Err(); err != nil {
			return err
		}
	}
	start, end, err := w.ds.childRange(id)
	if err != nil {
		return err
	}
	if w.ds.leaf(id) {
		// The format stores suffix "+.example" and its implied exact leaf
		// "example" in a rune-reversed trie. Two extra edges ('.','+') to a
		// leaf prove the exact rule is redundant, without building any keys.
		skip, err := w.ds.hasSuffixTwin(start, end)
		if err != nil {
			return err
		}
		if !skip {
			key := w.key[:0]
			for p := w.path[:depth]; len(p) > 0; {
				last := p[len(p)-1]
				if last < utf8.RuneSelf {
					key = append(key, last)
					p = p[:len(p)-1]
					continue
				}
				r, size := utf8.DecodeLastRune(p)
				key = utf8.AppendRune(key, r)
				p = p[:len(p)-size]
			}
			if err = w.sink.emit(key); err != nil {
				return err
			}
		}
	}
	if start < end && depth == len(w.path) {
		return errDomainTrie
	}
	for i := start; i < end; i++ {
		w.path[depth] = w.ds.labels[i]
		if err := w.node(i+1, depth+1); err != nil {
			return err
		}
	}
	return nil
}
func walkDomains(w *wire, sink *ruleSink) error {
	leafWire, err := w.table(8, maxPreviewMemory/8)
	if err != nil {
		return err
	}
	endWire, err := w.table(8, maxPreviewMemory/8)
	if err != nil {
		return err
	}
	labels, err := w.table(1, maxPreviewMemory/8)
	if err != nil {
		return err
	}
	if len(labels) == 0 {
		return errDomainTrie
	}
	nodes := len(labels) + 1
	leaves, err := words(leafWire, nodes)
	if err != nil {
		return err
	}
	ends, err := words(endWire, 2*nodes-1)
	if err != nil {
		return err
	}
	if ones(ends) != nodes {
		return errDomainTrie
	}
	leafCount := ones(leaves)
	if leafCount > maxPreviewRules {
		return errDomainTrie
	}
	ds := domainSet{leaves: leaves, ends: ends, labels: labels}
	ds.selects, ds.ranks = bitmap.IndexSelect32R64(ds.ends)
	sink.reserve(leafCount)
	v := domainWalk{ds: &ds, sink: sink}
	if err := v.node(0, 0); err != nil {
		return err
	}
	if v.seen != nodes {
		return errDomainTrie
	}
	return nil
}
