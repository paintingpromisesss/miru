package mrs

import (
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/klauspost/compress/zstd"
)

func TestDecodeMRSFixtures(t *testing.T) {
	encoder, err := zstd.NewWriter(nil, zstd.WithEncoderCRC(true))
	if err != nil {
		t.Fatal(err)
	}
	defer encoder.Close()
	for _, tc := range []struct {
		kind RuleType
		want []string
	}{
		{TypeDomain, []string{"a", "b"}},
		{TypeIPCIDR, []string{"192.0.2.0/24", "2001:db8::/127"}},
	} {
		t.Run(string(tc.kind), func(t *testing.T) {
			raw := readFixture(t, string(tc.kind))
			for _, data := range [][]byte{raw, encoder.EncodeAll(raw, nil)} {
				got, err := DecodeAny(data)
				if err != nil {
					t.Fatal(err)
				}
				if got.Type != tc.kind || got.Count != len(tc.want) || !slices.Equal(got.Rules, tc.want) {
					t.Fatalf("got %+v, want %s %v", got, tc.kind, tc.want)
				}
			}
		})
	}
}

func readFixture(t testing.TB, kind string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + kind + ".mrs")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestDecodeMRSRejectsInvalidInput(t *testing.T) {
	raw := readFixture(t, "domain")
	encoder, err := zstd.NewWriter(nil, zstd.WithEncoderCRC(true))
	if err != nil {
		t.Fatal(err)
	}
	defer encoder.Close()
	compressed := encoder.EncodeAll(raw, nil)
	badVersion := slices.Clone(raw)
	badVersion[3]++
	for _, data := range [][]byte{raw[:3], raw[:len(raw)-1], compressed[:len(compressed)-1], badVersion} {
		if got, err := DecodeMRS(data); err == nil || got != nil {
			t.Fatalf("expected only an error for %d bytes, got %+v, %v", len(data), got, err)
		}
	}
	if _, err := DecodeAny(badVersion); !errors.Is(err, ErrInvalidVersion) {
		t.Fatalf("expected unsupported version, got %v", err)
	}
}

func FuzzDecodeMRS(f *testing.F) {
	for _, kind := range []string{"domain", "ipcidr"} {
		f.Add(readFixture(f, kind))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		got, err := DecodeMRS(data)
		if (got == nil) == (err == nil) {
			t.Fatalf("expected either a ruleset or an error, got %+v, %v", got, err)
		}
	})
}
