package mrs

import (
	"context"
	"encoding/binary"
	"errors"
	"math/bits"
	"unicode/utf8"
)

const maxDomainDepth = 512

var errDomainTrie = errors.New("invalid or oversized domain trie")

type domainSet struct {
	leaves, ends []uint64
	labels       []byte
	levels       []int // wire bit position of first node at each depth
	terminals    int
}

// LOUDS is low-bit-first within network-order words. Validate lengths against
// real bytes before allocating anything, including on 32-bit Go targets.
func words(src []byte, nBits int) ([]uint64, error) {
	n := (nBits + 63) / 64
	if len(src)/8 != n {
		return nil, errDomainTrie
	}
	out := make([]uint64, n)
	for i := range out {
		out[i] = binary.BigEndian.Uint64(src[8*i:])
	}
	if rem := nBits % 64; rem != 0 {
		mask := uint64(1)<<rem - 1
		if out[n-1] & ^mask != 0 {
			return nil, errDomainTrie
		}
	}
	return out, nil
}
func (ds *domainSet) leaf(i int) bool { return ds.leaves[i>>6]&(uint64(1)<<(i&63)) != 0 }

// Find the next one (end of this node's child labels). A valid byte trie
// cannot have more than 256 children at any node.
func (ds *domainSet) separator(pos int) int {
	i := pos >> 6
	if i >= len(ds.ends) {
		return -1
	}
	if v := ds.ends[i] >> uint(pos&63); v != 0 {
		return pos + bits.TrailingZeros64(v)
	}
	last := min(len(ds.ends)-1, (pos+256)>>6)
	for i++; i <= last; i++ {
		if v := ds.ends[i]; v != 0 {
			return i*64 + bits.TrailingZeros64(v)
		}
	}
	return -1
}

func readDomainSet(ctx context.Context, w *wire, lim decodeLimits) (*domainSet, error) {
	rawLeaves, err := w.table(8, lim.wire/8)
	if err != nil {
		return nil, err
	}
	rawEnds, err := w.table(8, lim.wire/8)
	if err != nil {
		return nil, err
	}
	labels, err := w.table(1, lim.labels)
	if err != nil {
		return nil, err
	}
	if len(labels) == 0 {
		return nil, errDomainTrie
	}
	n := len(labels) + 1
	leaves, err := words(rawLeaves, n)
	if err != nil {
		return nil, err
	}
	ends, err := words(rawEnds, 2*n-1)
	if err != nil {
		return nil, err
	}
	ds := &domainSet{leaves: leaves, ends: ends, labels: labels}
	for _, v := range leaves {
		ds.terminals += bits.OnesCount64(v)
	}
	// A single "+.name" may have two physical terminal nodes. The independent
	// visible-rule cap is checked exactly when compact rules are emitted.
	if ds.leaf(0) || ds.terminals == 0 || ds.terminals > 2*lim.rules {
		return nil, errDomainTrie
	}
	ds.levels = make([]int, 0, 32)
	id, pos := 0, 0
	for width := 1; width != 0; {
		if len(ds.levels) > maxDomainDepth || width > n-id {
			return nil, errDomainTrie
		}
		ds.levels = append(ds.levels, pos)
		next := 0
		for i := 0; i < width; i++ {
			if id&4095 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
			}
			end := ds.separator(pos)
			degree := end - pos
			if end < pos || degree > 256 || end >= 2*n-1 {
				return nil, errDomainTrie
			}
			first := pos - id
			if first < 0 || degree > len(labels)-first || (degree > 0 && first+1 <= id) {
				return nil, errDomainTrie
			}
			if degree == 0 && !ds.leaf(id) {
				return nil, errDomainTrie // every dead end must terminate a rule
			}
			if degree > 1 {
				// Encoded traversal order need not be sorted, but two edges for
				// the same byte would make suffix pairing ambiguous.
				var used [4]uint64
				for _, c := range labels[first : first+degree] {
					mask := uint64(1) << (c & 63)
					if used[c>>6]&mask != 0 {
						return nil, errDomainTrie
					}
					used[c>>6] |= mask
				}
			}
			next += degree
			pos = end + 1
			id++
		}
		width = next
	}
	if id != n || pos != 2*n-1 {
		return nil, errDomainTrie
	}
	return ds, nil
}

type domainWalk struct {
	ds           *domainSet
	sink         *ruleSink
	cursors      [maxDomainDepth + 1]int
	path         [maxDomainDepth]byte
	terminalPath [maxDomainDepth + 1]bool
	key          [maxDomainDepth * utf8.UTFMax]byte
}

// At a given depth DFS visits nodes in the same sibling order as their BFS
// numbers in the serialized trie. One forward cursor per level therefore
// replaces per-node rank/select lookups and their allocated index.
func (ds *domainSet) walk(sink *ruleSink) error {
	sink.reserve(min(ds.terminals, sink.limits.rules))
	w := domainWalk{ds: ds, sink: sink}
	copy(w.cursors[:], ds.levels)
	return w.node(0, 0)
}

// Inspect a possible '.','+' path without advancing the traversal. At entry the
// next depth's cursor is positioned at the first child of the current node.
func (w *domainWalk) hasSuffixTwin(first, limit, depth int) bool {
	for edge := first; edge < limit; edge++ {
		if w.ds.labels[edge] != '.' {
			continue
		}
		pos := w.cursors[depth+1]
		for child := first + 1; child < edge+1; child++ {
			pos = w.ds.separator(pos) + 1
		}
		child := edge + 1
		end := w.ds.separator(pos)
		for j := pos - child; j < end-child; j++ {
			if w.ds.labels[j] == '+' && w.ds.leaf(j+1) {
				return true
			}
		}
	}
	return false
}

func (w *domainWalk) node(id, depth int) error {
	if id&1023 == 0 {
		if err := w.sink.ctx.Err(); err != nil {
			return err
		}
	}
	pos := w.cursors[depth]
	end := w.ds.separator(pos)
	first, limit := pos-id, end-id
	w.cursors[depth] = end + 1
	terminal := w.ds.leaf(id)
	w.terminalPath[depth] = terminal
	if terminal && !w.hasSuffixTwin(first, limit, depth) {
		p := w.path[:depth]
		// '+.x' and '.x' use the same internal wildcard key; only the former
		// has an exact terminal two edges above. Preserve the distinction.
		if depth >= 2 && p[depth-1] == '+' && p[depth-2] == '.' && !w.terminalPath[depth-2] {
			p = p[:depth-1]
		}
		key := w.key[:0]
		for len(p) > 0 {
			last := p[len(p)-1]
			if last < utf8.RuneSelf {
				key = append(key, last)
				p = p[:len(p)-1]
				continue
			}
			r, n := utf8.DecodeLastRune(p)
			key = utf8.AppendRune(key, r)
			p = p[:len(p)-n]
		}
		if err := w.sink.emit(key); err != nil {
			return err
		}
	}
	for i := first; i < limit; i++ {
		w.path[depth] = w.ds.labels[i]
		if err := w.node(i+1, depth+1); err != nil {
			return err
		}
	}
	return nil
}
