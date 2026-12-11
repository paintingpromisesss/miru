package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

func TestOperationDiagnosticFirstFailureAndRedaction(t *testing.T) {
	var log bytes.Buffer
	s := New(Config{})
	s.traces.logger = slog.New(slog.NewJSONHandler(&log, nil))
	h := http.Header{}
	op := s.beginOperation(h, "mutation")
	if operationFrom(operationContext(context.Background(), op)) != op {
		t.Fatal("trace lost")
	}
	op.selection("https://fixture-secret", "Bearer fixture-secret")
	op.step("fixture-secret")
	op.revisionBytes([]byte("secret: fixture-secret\n"))
	op.selection("nikki_hot_reload", "routing_only")
	op.step("controller")
	op.failure("hot_reload_failed")
	op.fallback("attempted")
	op.step("fallback")
	op.fallback("failed")
	op.rollback("attempted")
	op.step("recovery")
	op.failure("fixture-secret")
	op.rollback("failed")
	op.finish(502)
	snap := op.snapshot()
	if h.Get("X-Miru-Operation") != snap.ID || len(snap.Revision) != 64 || snap.FirstFailure.Stage != "controller" || snap.FirstFailure.Code != "hot_reload_failed" || snap.Rollback != "failed" || snap.Fallback != "failed" || snap.Status != "failed" {
		t.Fatalf("invalid evidence: %+v", snap)
	}
	b, _ := json.Marshal(snap)
	if strings.Contains(string(b), "fixture-secret") || strings.Contains(log.String(), "fixture-secret") || !strings.Contains(log.String(), snap.ID) {
		t.Fatal("unsafe or uncorrelated output")
	}
}
func TestOperationDiagnosticsBoundedAndIsolated(t *testing.T) {
	s := New(Config{})
	empty := httptest.NewRecorder()
	s.handleOperation(empty, httptest.NewRequest("GET", "/api/operations/latest", nil))
	if empty.Code != 200 || strings.TrimSpace(empty.Body.String()) != "{\"operation\":null}" {
		t.Fatalf("fresh history: %d %s", empty.Code, empty.Body)
	}
	var ids []string
	for i := 0; i < 18; i++ {
		op := s.beginOperation(http.Header{}, "manual_reload")
		ids = append(ids, op.snapshot().ID)
		var wg sync.WaitGroup
		for j := 0; j < 20; j++ {
			wg.Add(1)
			go func() { defer wg.Done(); op.step("providers"); _ = op.snapshot() }()
		}
		wg.Wait()
		for j := 0; j < 40; j++ {
			op.step("controller")
			op.step("providers")
		}
		op.finish(200)
		if len(op.snapshot().Events) > 32 {
			t.Fatal("unbounded events")
		}
	}
	get := func(id string) (int, string) {
		w := httptest.NewRecorder()
		s.handleOperation(w, httptest.NewRequest("GET", "/api/operations/"+id, nil))
		return w.Code, w.Body.String()
	}
	if c, _ := get(ids[0]); c != 404 {
		t.Fatal("not evicted")
	}
	if c, b := get(ids[2]); c != 200 || !strings.Contains(b, ids[2]) || strings.Contains(b, ids[17]) {
		t.Fatal("wrong ID")
	}
	if c, b := get("latest"); c != 200 || !strings.Contains(b, ids[17]) {
		t.Fatal("not latest")
	}
}

func TestDiagnosticsClassifyInvalidFileAndControllerOutage(t *testing.T) {
	for _, invalid := range []bool{false, true} {
		s, mux, path, _ := setupTestServer(t)
		s.apply = nil
		s.httpClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader("private controller fixture-secret")), Header: make(http.Header), Request: r}, nil
		})}
		if invalid {
			if err := os.WriteFile(path, []byte("rules: [fixture-secret"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/reload", nil))
		op := s.traces.lookup(w.Header().Get("X-Miru-Operation"))
		if op == nil {
			t.Fatal("no trace")
		}
		tr := op.snapshot()
		want := "controller_unavailable"
		if invalid {
			want = "invalid_profile"
		}
		if tr.FirstFailure == nil || tr.FirstFailure.Code != want || tr.Status != "failed" {
			t.Fatalf("wrong first failure: %+v", tr)
		}
		b, _ := json.Marshal(tr)
		if strings.Contains(string(b), "fixture-secret") {
			t.Fatal("leaked upstream detail")
		}
	}
}
