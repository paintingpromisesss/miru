package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func pagedFixture(t *testing.T, data, format string) (http.Handler, string) {
	t.Helper()
	_, mux, _, dir := newRuleCacheServer(t, "rule-providers:\n  fixture:\n    type: file\n    behavior: classical\n    path: ./rules/list\n    format: "+format+"\n", "", func() error { return nil })
	file := filepath.Join(dir, "list")
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return mux, file
}
func previewRequest(t *testing.T, h http.Handler, export bool, opts map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	body := map[string]any{"provider": "fixture"}
	for k, v := range opts {
		body[k] = v
	}
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/rules/preview"
	if export {
		path += "/export"
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(string(b))))
	return rec
}

type testPreviewPage struct {
	Rules                         []string
	Count, Matched, Offset, Limit int
	Version                       string
}

func readPage(t *testing.T, rec *httptest.ResponseRecorder) testPreviewPage {
	t.Helper()
	p := testPreviewPage{}
	if rec.Code != 200 {
		t.Fatalf("HTTP %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPagedPreviewSearchAndVersion(t *testing.T) {
	var lines []string
	for i := range 1243 {
		lines = append(lines, fmt.Sprintf("rule-%04d", i))
	}
	content := strings.Join(lines, "\n") + "\n"
	h, path := pagedFixture(t, content, "text")
	first := readPage(t, previewRequest(t, h, false, nil))
	if first.Count != 1243 || first.Matched != 1243 || first.Limit != 500 || first.Offset != 0 || len(first.Version) != 64 || !slices.Equal(first.Rules, lines[:500]) {
		t.Fatalf("first: count=%d matched=%d limit=%d offset=%d version=%s rows=%d", first.Count, first.Matched, first.Limit, first.Offset, first.Version, len(first.Rules))
	}
	second := readPage(t, previewRequest(t, h, false, map[string]any{"offset": 500, "limit": 1000, "version": first.Version}))
	if second.Offset != 500 || second.Limit != 500 || second.Version != first.Version || !slices.Equal(second.Rules, lines[500:1000]) {
		t.Fatalf("second page: offset=%d limit=%d rows=%d", second.Offset, second.Limit, len(second.Rules))
	}
	filtered := readPage(t, previewRequest(t, h, false, map[string]any{"search": "RULE-12", "version": first.Version}))
	if filtered.Count != 1243 || filtered.Matched != 43 || !slices.Equal(filtered.Rules, lines[1200:]) {
		t.Fatalf("filtered page: count=%d matched=%d rows=%d", filtered.Count, filtered.Matched, len(filtered.Rules))
	}
	empty := readPage(t, previewRequest(t, h, false, map[string]any{"search": "nothing", "version": first.Version}))
	if empty.Rules == nil || len(empty.Rules) != 0 || empty.Matched != 0 {
		t.Errorf("empty results %+v", empty)
	}
	if rec := previewRequest(t, h, false, map[string]any{"offset": 1}); rec.Code != http.StatusBadRequest {
		t.Errorf("unpinned continuation HTTP %d", rec.Code)
	}
	if err := os.WriteFile(path, []byte("replacement\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, export := range []bool{false, true} {
		rec := previewRequest(t, h, export, map[string]any{"version": first.Version})
		if rec.Code != http.StatusConflict || strings.Contains(rec.Body.String(), "replacement") {
			t.Errorf("stale export=%v: %d %q", export, rec.Code, rec.Body.String())
		}
	}
}

func TestPreviewExportFullAndValidated(t *testing.T) {
	cases := []struct {
		name, format, body string
		want               []string
	}{
		{"text", "text", "# ignored\nfirst\nsecond\nlast\n", []string{"first", "second", "last"}},
		{"yaml", "yaml", "meta: 2\npayload: [first, second, last]\n", []string{"first", "second", "last"}},
	}
	for _, kind := range []string{"domain", "ipcidr"} {
		data, err := os.ReadFile("../mrs/testdata/" + kind + ".mrs")
		if err != nil {
			t.Fatal(err)
		}
		cases = append(cases, struct {
			name, format, body string
			want               []string
		}{kind, "mrs", string(data), nil})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := pagedFixture(t, tc.body, tc.format)
			page := readPage(t, previewRequest(t, h, false, nil))
			if tc.want != nil && !slices.Equal(page.Rules, tc.want) {
				t.Fatalf("rules %q", page.Rules)
			}
			got := previewRequest(t, h, true, map[string]any{"version": page.Version})
			if got.Code != 200 || !strings.HasPrefix(got.Header().Get("Content-Type"), "text/plain") || !strings.HasPrefix(got.Header().Get("Content-Disposition"), "attachment;") || got.Body.String() != strings.Join(page.Rules, "\n")+"\n" {
				t.Fatalf("export %d %v %q", got.Code, got.Header(), got.Body.String())
			}
		})
	}
	t.Run("invalid source cannot begin download", func(t *testing.T) {
		h, _ := pagedFixture(t, "MRS", "mrs")
		rec := previewRequest(t, h, true, nil)
		if rec.Code != 422 || rec.Header().Get("Content-Disposition") != "" || !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("HTTP %d: %v", rec.Code, rec.Header())
		}
	})
}

type cancelExportWriter struct {
	*httptest.ResponseRecorder
	cancel context.CancelFunc
	calls  int
	size   int
}

func (w *cancelExportWriter) Write(p []byte) (int, error) {
	w.calls++
	w.size += len(p)
	w.cancel()
	return len(p), nil
}

func TestPreviewExportStopsAfterFirstChunkOnCancel(t *testing.T) {
	var b strings.Builder
	for i := range 20000 {
		b.WriteString("example-" + strconv.Itoa(i) + "\n")
	}
	h, _ := pagedFixture(t, b.String(), "text")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rec := &cancelExportWriter{ResponseRecorder: httptest.NewRecorder(), cancel: cancel}
	h.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, "POST", "/api/rules/preview/export", strings.NewReader(`{"provider":"fixture"}`)))
	if rec.Code != 200 || rec.calls != 1 || rec.size >= b.Len() {
		t.Fatalf("HTTP %d writes=%d emitted=%d of %d", rec.Code, rec.calls, rec.size, b.Len())
	}
}

func TestPreviewBoundsApplyAcrossFormats(t *testing.T) {
	for _, tc := range []struct{ name, format, content string }{
		{"long text rule", "text", strings.Repeat("d", maxPreviewRowBytes+1)},
		{"yaml input size", "yaml", "#" + strings.Repeat("d", maxYAMLPreviewBytes) + "\npayload: []"},
		{"expanded rules", "yaml", "label: &r " + strings.Repeat("x", maxPreviewRowBytes) + "\npayload:\n" + strings.Repeat("  - *r\n", maxDecodedPreviewBytes/maxPreviewRowBytes+1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := pagedFixture(t, tc.content, tc.format)
			for _, export := range []bool{false, true} {
				rec := previewRequest(t, h, export, nil)
				if rec.Code != http.StatusUnprocessableEntity || rec.Header().Get("Content-Disposition") != "" {
					t.Fatalf("export=%v status=%d headers=%v", export, rec.Code, rec.Header())
				}
			}
		})
	}
}
