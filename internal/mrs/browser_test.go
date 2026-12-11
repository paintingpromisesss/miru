package mrs

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

// v1.19.32: mihomo convert-ruleset domain text rules.txt upstream-suffix.mrs.
// Exact, suffix-only, exact+suffix and one-label wildcard must stay distinct.
func TestMihomoSuffixOnlyGolden(t *testing.T) {
	got, err := DecodeMRS(readFixture(t, "upstream-suffix"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"*.wild.example", "+.paired.example", ".example.org", "exact.example"}
	if !slices.Equal(got.Rules, want) {
		t.Fatalf("effective rules = %q; upstream = %q", got.Rules, want)
	}
}

func TestPhysicalLeavesAreNotDisplayRules(t *testing.T) {
	if testing.Short() {
		t.Skip("large native fixture")
	}
	raw, want := makeDomainFixture(189000) // More than 200000 physical leaves for 189000 displayed rules.
	_, n, err := VisitMRS(context.Background(), raw, nil)
	if err != nil || n != len(want) {
		t.Fatalf("count=%d error=%v want=%d", n, err, len(want))
	}
}

func TestBrowserPageAndExportReuseSnapshot(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		gen  func(int) ([]byte, []string)
		q    string
	}{{"domain", makeDomainFixture, "УЗЕЛ"}, {"ipcidr", makeIPFixture, "10."}} {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := tc.gen(1800)
			compressed := compressedFixture(t, raw)
			v, err := OpenBrowserMRS(ctx, compressed)
			if err != nil {
				t.Fatal(err)
			}
			clear(compressed) // no future page or export may re-read the input archive
			var ref []string
			kind, n, err := VisitMRS(ctx, raw, func(row string) error { ref = append(ref, row); return nil })
			if err != nil || v.Type() != kind || v.Count() != n {
				t.Fatalf("open %s %d vs %s %d (%v)", v.Type(), v.Count(), kind, n, err)
			}
			for _, query := range []string{"", "never-gonna-match", tc.q} {
				var want []string
				for _, r := range ref {
					if strings.Contains(strings.ToLower(r), strings.ToLower(query)) {
						want = append(want, r)
					}
				}
				p, e := v.Page(ctx, query, 3, 7)
				if e != nil {
					t.Fatal(e)
				}
				rows := want[min(3, len(want)):min(10, len(want))]
				if p.Matched != len(want) || p.Count != n || p.Offset != 3 || p.Limit != 7 || p.Type != kind || !slices.Equal(p.Rules, rows) {
					t.Fatalf("q=%q page=%+v want=%q/%d", query, p, rows, len(want))
				}
			}
			var out bytes.Buffer
			if err := v.Export(ctx, func(p []byte) error {
				if len(p) > 65536 {
					t.Fatal("unbounded chunk")
				}
				_, e := out.Write(p)
				return e
			}); err != nil {
				t.Fatal(err)
			}
			if out.String() != strings.Join(ref, "\n")+"\n" {
				t.Fatal("export differs from unfiltered traversal")
			}
			stopped := errors.New("stop")
			calls := 0
			if err := v.Export(ctx, func([]byte) error { calls++; return stopped }); !errors.Is(err, stopped) || calls != 1 {
				t.Fatalf("stop %d %v", calls, err)
			}
			if _, err := v.Page(ctx, strings.Repeat("x", 257), 0, 1); err == nil {
				t.Fatal("missing query cap")
			}
			if _, err := v.Page(ctx, "", -1, 1); err == nil {
				t.Fatal("accepted negative offset")
			}
			c, cancel := context.WithCancel(ctx)
			cancel()
			if _, err := v.Page(c, "", 0, 10); !errors.Is(err, context.Canceled) {
				t.Fatalf("cancel: %v", err)
			}
		})
	}
}
func TestBrowserOpenRejectsInvalidWithoutSnapshot(t *testing.T) {
	for _, b := range [][]byte{{}, []byte("DOMAIN,example.org"), append(readFixture(t, "domain"), 0), readFixture(t, "ipcidr")[:32]} {
		view, err := OpenBrowserMRS(context.Background(), b)
		if err == nil || view != nil {
			t.Fatalf("bad snapshot: %v %v", view, err)
		}
	}
}

func TestBrowserRejectsAmbiguousDomainStructure(t *testing.T) {
	makeBad := func(edit func([]byte)) []byte { raw := readFixture(t, "domain"); edit(raw); return raw }
	cases := map[string][]byte{
		"exact empty root":             makeBad(func(raw []byte) { raw[37] |= 1 }),
		"dead end without rule":        makeBad(func(raw []byte) { raw[37] &^= 2 }),
		"duplicate byte from a parent": makeBad(func(raw []byte) { raw[len(raw)-1] = raw[len(raw)-2] }),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if v, err := OpenBrowserMRS(context.Background(), raw); err == nil || v != nil {
				t.Fatalf("accepted %s", name)
			}
		})
	}
}

func TestBrowserPinsRawInputAndBoundsPages(t *testing.T) {
	raw, _ := makeDomainFixture(700)
	v, err := OpenBrowserMRS(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	clear(raw)
	for _, limit := range []int{0, 501} {
		page, err := v.Page(context.Background(), "", 0, limit)
		if err != nil {
			t.Fatal(err)
		}
		if page.Matched != 700 || len(page.Rules) != 500 || page.Limit != 500 {
			t.Fatalf("bad page size %d/%d/%d", page.Matched, len(page.Rules), page.Limit)
		}
	}
	if v, err := OpenBrowserMRS(context.Background(), make([]byte, BrowserInputLimit+1)); err == nil || v != nil {
		t.Fatal("over-limit archive accepted")
	}
}

func TestBrowserCountsLineTerminatorsInExpandedBudget(t *testing.T) {
	ctx := context.Background()
	lim := browserLimits
	lim.expanded = 3
	view, err := parseMRS(ctx, readFixture(t, "domain"), true, lim)
	if err != nil {
		t.Fatal(err)
	}
	if err := view.walk(&ruleSink{ctx: ctx}); err == nil {
		t.Fatal("accepted four serialized bytes under three-byte export limit")
	}
	lim.expanded = 4
	view, err = parseMRS(ctx, readFixture(t, "domain"), true, lim)
	if err != nil {
		t.Fatal(err)
	}
	if err := view.walk(&ruleSink{ctx: ctx}); err != nil {
		t.Fatal(err)
	}
}
