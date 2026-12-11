package mrs

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"testing"

	"github.com/klauspost/compress/zstd"
)

// makeDomainFixture independently encodes the MRS v1 breadth-first trie. Expected
// output comes from the explicit input names, not from either decoder.
func makeDomainFixture(n int) (raw []byte, want []string) {
	var keys []string
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("edge-%05d.zone-%02d.example", i, i%53)
		if i%127 == 0 {
			name = fmt.Sprintf("узел-%d.пример", i)
		}
		keys = append(keys, fixtureReverse(name))
		if i%17 == 0 {
			name = "+." + name
			keys = append(keys, fixtureReverse(name))
		}
		want = append(want, name)
	}
	slices.Sort(keys)
	slices.Sort(want)
	type group struct{ start, end, depth int }
	q := []group{{0, len(keys), 0}}
	var leaf, labelsEnd []uint64
	ensure := func(v *[]uint64, i int) {
		for len(*v) <= i/64 {
			*v = append(*v, 0)
		}
	}
	set := func(v *[]uint64, i int) { ensure(v, i); (*v)[i/64] |= uint64(1) << (i % 64) }
	var labels []byte
	bit := 0
	for node := 0; node < len(q); node++ {
		g := q[node]
		i := g.start
		ensure(&leaf, node)
		if i < g.end && len(keys[i]) == g.depth {
			set(&leaf, node)
			i++
		}
		for i < g.end {
			c := keys[i][g.depth]
			j := i + 1
			for j < g.end && keys[j][g.depth] == c {
				j++
			}
			labels = append(labels, c)
			q = append(q, group{i, j, g.depth + 1})
			i = j
			bit++
		}
		set(&labelsEnd, bit)
		bit++
	}
	var out bytes.Buffer
	writeFixtureHeader(&out, 0, int64(n))
	for _, ws := range [][]uint64{leaf, labelsEnd} {
		binary.Write(&out, binary.BigEndian, int64(len(ws)))
		binary.Write(&out, binary.BigEndian, ws)
	}
	binary.Write(&out, binary.BigEndian, int64(len(labels)))
	out.Write(labels)
	return out.Bytes(), want
}
func fixtureReverse(s string) string { v := []rune(s); slices.Reverse(v); return string(v) }
func writeFixtureHeader(out *bytes.Buffer, behavior byte, n int64) {
	out.WriteString("MRS\x01")
	out.WriteByte(behavior)
	binary.Write(out, binary.BigEndian, n)
	binary.Write(out, binary.BigEndian, int64(0))
	out.WriteByte(1)
}
func compressedFixture(t testing.TB, data []byte) []byte {
	t.Helper()
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderCRC(true), zstd.WithEncoderConcurrency(1))
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	return enc.EncodeAll(data, nil)
}
func TestLargeDomainCompatibility(t *testing.T) {
	for _, n := range []int{44096, 73000} {
		t.Run(strconv.Itoa(n), func(t *testing.T) {
			raw, want := makeDomainFixture(n)
			for _, in := range [][]byte{raw, compressedFixture(t, raw)} {
				got, err := DecodeMRS(in)
				if err != nil {
					t.Fatal(err)
				}
				if got.Type != TypeDomain || got.Count != n || len(got.Rules) != len(want) {
					t.Fatalf("type=%s count=%d rules=%d", got.Type, got.Count, len(got.Rules))
				}
				if !slices.Equal(got.Rules, want) {
					t.Fatal("domain content/order mismatch")
				}
			}
		})
	}
}
func makeIPFixture(n int) ([]byte, []string) {
	var out bytes.Buffer
	writeFixtureHeader(&out, 1, int64(n))
	binary.Write(&out, binary.BigEndian, int64(n))
	var want []string
	for i := 0; i < n; i++ {
		// Disjoint three-address ranges split to /31 and /32 in legacy order.
		raw := [4]byte{10, byte(i >> 14), byte(i >> 6), byte(i << 2)}
		from := netip.AddrFrom4(raw)
		to := from.Next().Next()
		a, b := from.As16(), to.As16()
		out.Write(a[:])
		out.Write(b[:])
		want = append(want, netip.PrefixFrom(from, 31).String(), netip.PrefixFrom(to, 32).String())
	}
	return out.Bytes(), want
}
func TestLargeIPCompatibility(t *testing.T) {
	raw, want := makeIPFixture(36500)
	got, err := DecodeMRS(compressedFixture(t, raw))
	if err != nil {
		t.Fatal(err)
	}
	if got.Type != TypeIPCIDR || got.Count != 36500 || !slices.Equal(got.Rules, want) {
		t.Fatal("IP content/order mismatch")
	}
}
func BenchmarkDecode44096(b *testing.B) {
	raw, _ := makeDomainFixture(44096)
	for _, tc := range []struct {
		name string
		data []byte
	}{{"raw", raw}, {"zstd", compressedFixture(b, raw)}} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(tc.data)))
			for b.Loop() {
				got, err := DecodeMRS(tc.data)
				if err != nil || len(got.Rules) != 44096 {
					b.Fatalf("incomplete decode: %v", err)
				}
			}
		})
	}
}
