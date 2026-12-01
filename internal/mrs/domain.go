package mrs

import (
	"encoding/binary"
	"errors"
	"io"
	"slices"

	"github.com/openacid/low/bitmap"
)

type domainSet struct {
	leaves      []uint64
	labelBitmap []uint64
	labels      []byte
	ranks       []int32
	selects     []int32
}

func readDomainSet(r io.Reader) ([]string, error) {
	var version [1]byte
	if _, err := io.ReadFull(r, version[:]); err != nil {
		return nil, err
	}
	if version[0] != 1 {
		return nil, ErrInvalidVersion
	}

	ds := &domainSet{}
	var length int64

	if err := binary.Read(r, binary.BigEndian, &length); err != nil {
		return nil, err
	}
	if length < 1 || length > maxPreviewMemory/8 {
		return nil, errors.New("invalid leaves length")
	}
	ds.leaves = make([]uint64, length)
	for i := int64(0); i < length; i++ {
		if err := binary.Read(r, binary.BigEndian, &ds.leaves[i]); err != nil {
			return nil, err
		}
	}

	if err := binary.Read(r, binary.BigEndian, &length); err != nil {
		return nil, err
	}
	if length < 1 || length > maxPreviewMemory/8 {
		return nil, errors.New("invalid labelBitmap length")
	}
	ds.labelBitmap = make([]uint64, length)
	for i := int64(0); i < length; i++ {
		if err := binary.Read(r, binary.BigEndian, &ds.labelBitmap[i]); err != nil {
			return nil, err
		}
	}

	if err := binary.Read(r, binary.BigEndian, &length); err != nil {
		return nil, err
	}
	if length < 1 || length > maxPreviewMemory/8 {
		return nil, errors.New("invalid labels length")
	}
	ds.labels = make([]byte, length)
	if _, err := io.ReadFull(r, ds.labels); err != nil {
		return nil, err
	}

	ds.selects, ds.ranks = bitmap.IndexSelect32R64(ds.labelBitmap)

	var rawKeys []string
	if !ds.traverse(0, 0, nil, &rawKeys) {
		return nil, errors.New("invalid or oversized domain trie")
	}
	slices.Sort(rawKeys)

	// Remove trie internal markers (+.xxx)
	finalRules := make([]string, 0, len(rawKeys))
	for _, key := range rawKeys {
		if _, ok := slices.BinarySearch(rawKeys, "+."+key); ok {
			continue
		}
		finalRules = append(finalRules, key)
	}

	return finalRules, nil
}

func (ds *domainSet) traverse(nodeID, bmIdx int, currentKey []byte, rawKeys *[]string) bool {
	if nodeID < 0 || nodeID >= len(ds.leaves)*64 || bmIdx < 0 || bmIdx >= len(ds.labelBitmap)*64 || len(currentKey) > 512 {
		return false
	}
	if getBit(ds.leaves, nodeID) != 0 {
		if len(*rawKeys) >= maxPreviewRules {
			return false
		}
		*rawKeys = append(*rawKeys, reverseRunes(string(currentKey)))
	}

	for ; ; bmIdx++ {
		if bmIdx >= len(ds.labelBitmap)*64 {
			return false
		}
		if getBit(ds.labelBitmap, bmIdx) != 0 {
			return true
		}
		labelIdx := bmIdx - nodeID
		if labelIdx < 0 || labelIdx >= len(ds.labels) {
			return false
		}
		nextLabel := ds.labels[labelIdx]
		currentKey = append(currentKey, nextLabel)
		// Rank excludes bmIdx, which is an edge (zero bit).
		onesBefore, _ := bitmap.Rank64(ds.labelBitmap, ds.ranks, int32(bmIdx))
		nextNodeID := bmIdx + 1 - int(onesBefore)
		if nextNodeID <= nodeID || nextNodeID > len(ds.labels) || nextNodeID > int(ds.ranks[len(ds.ranks)-1]) {
			return false
		}
		separator, _ := bitmap.Select32R64(ds.labelBitmap, ds.selects, ds.ranks, int32(nextNodeID-1))
		if int(separator) <= bmIdx || !ds.traverse(nextNodeID, int(separator)+1, currentKey, rawKeys) {
			return false
		}
		currentKey = currentKey[:len(currentKey)-1]
	}
}

func getBit(bm []uint64, i int) uint64 {
	return bm[i>>6] & (1 << uint(i&63))
}

func reverseRunes(s string) string {
	r := []rune(s)
	for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
		r[i], r[j] = r[j], r[i]
	}
	return string(r)
}
