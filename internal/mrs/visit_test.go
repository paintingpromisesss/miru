package mrs

import (
	"context"
	"encoding/binary"
	"errors"
	"slices"
	"testing"
)

func TestVisitMRS(t *testing.T) {
	for _, tc := range []struct {
		name string
		mk   func(int) ([]byte, []string)
		kind RuleType
	}{{"domain", makeDomainFixture, TypeDomain}, {"ip", makeIPFixture, TypeIPCIDR}} {
		t.Run(tc.name, func(t *testing.T) {
			raw, want := tc.mk(900)
			var reference []string
			for _, in := range [][]byte{raw, compressedFixture(t, raw)} {
				var seen []string
				typ, n, err := VisitMRS(context.Background(), in, func(s string) error { seen = append(seen, s); return nil })
				if err != nil || typ != tc.kind || n != len(want) {
					t.Fatalf("got %s/%d: %v", typ, n, err)
				}
				if reference != nil && !slices.Equal(seen, reference) {
					t.Fatal("unstable iteration")
				}
				reference = slices.Clone(seen)
				if typ == TypeDomain {
					slices.Sort(seen)
				}
				if !slices.Equal(seen, want) {
					t.Fatal("visit content mismatch")
				}
				c, m, err := VisitMRS(context.Background(), in, nil)
				if c != typ || m != n || err != nil {
					t.Fatalf("count-only: %v %d %v", c, m, err)
				}
				stop := errors.New("visitor stopped")
				calls := 0
				_, _, err = VisitMRS(context.Background(), in, func(string) error { calls++; return stop })
				if calls != 1 || !errors.Is(err, stop) {
					t.Fatalf("callback stopped: %d %v", calls, err)
				}
				ctx, cancel := context.WithCancel(context.Background())
				calls = 0
				_, _, err = VisitMRS(ctx, in, func(string) error { calls++; cancel(); return nil })
				if calls != 1 || !errors.Is(err, context.Canceled) {
					t.Fatalf("cancelled: %d %v", calls, err)
				}
				_, _, err = VisitMRS(ctx, in, nil)
				if !errors.Is(err, context.Canceled) {
					t.Fatal("missed cancellation before decoding")
				}
			}
		})
	}
}
func TestMRSWireBudgetAndTableBounds(t *testing.T) {
	in := readFixture(t, "domain")
	in = append([]byte(nil), in...)
	// A table that fits the integer limits but not the available input must
	// be rejected before allocating a large table from its length.
	binary.BigEndian.PutUint64(in[22:30], uint64(maxPreviewMemory/8))
	if _, _, err := VisitMRS(context.Background(), in, nil); err == nil {
		t.Fatal("accepted incomplete table")
	}
	oversized := make([]byte, maxPreviewMemory+1)
	copy(oversized, readFixture(t, "domain"))
	for _, data := range [][]byte{oversized, compressedFixture(t, oversized)} {
		if _, _, err := VisitMRS(context.Background(), data, nil); err == nil {
			t.Fatal("accepted oversized wire data")
		}
	}
}

func TestExpandedBudgetAtBoundary(t *testing.T) {
	for _, tc := range []struct {
		name         string
		count, bytes int
		last         string
	}{
		{"rules", maxPreviewRules - 1, 0, "a"},
		{"bytes", 0, maxPreviewMemory - 2, "ab"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			s := ruleSink{ctx: context.Background(), count: tc.count, bytes: tc.bytes, visit: func(string) error { calls++; return nil }}
			if err := s.emit([]byte(tc.last)); err != nil {
				t.Fatalf("boundary: %v", err)
			}
			if err := s.emit([]byte("x")); err == nil || calls != 1 {
				t.Fatalf("past boundary: %v, %d calls", err, calls)
			}
		})
	}
}
