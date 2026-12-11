package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestStaleViewDoesNotMutateAnotherConfiguration(t *testing.T) {
	s, _, path, _ := setupTestServer(t)
	mux := http.NewServeMux()
	s.RegisterRoutes(mux)
	var applies int
	s.apply = func() error { applies++; return nil }
	snapshot := func() string {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/local", nil))
		var response struct {
			Revision string `json:"revision"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Revision == "" {
			t.Fatalf("no snapshot revision: %d %s", w.Code, w.Body.String())
		}
		return response.Revision
	}
	mutation := func(revision, expected, method, uri, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, uri, strings.NewReader(body))
		if revision != "" {
			r.Header.Set("If-Match", revision)
		}
		if expected != "" {
			r.Header.Set("X-Miru-Expected-Rule", expected)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	original := snapshot()
	add := `{"rule":"DOMAIN,example.org,DIRECT"}`
	if w := mutation("", "", http.MethodPost, "/api/raw-rules", add); w.Code != http.StatusPreconditionRequired {
		t.Fatalf("missing revision: %d %s", w.Code, w.Body.String())
	}
	if w := mutation(original, "", http.MethodPost, "/api/raw-rules", add); w.Code != 200 {
		t.Fatalf("first tab: %d %s", w.Code, w.Body.String())
	}
	second := snapshot()
	if original == second {
		t.Fatal("revision did not change")
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if w := mutation(original, "MATCH%2CDIRECT", http.MethodDelete, "/api/raw-rules?index=0", ""); w.Code != 409 {
		t.Fatalf("stale tab: %d %s", w.Code, w.Body.String())
	}
	if w := mutation(second, "MATCH%2CDIRECT", http.MethodDelete, "/api/raw-rules?index=0", ""); w.Code != 409 {
		t.Fatalf("wrong expected rule: %d %s", w.Code, w.Body.String())
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(before) || applies != 1 {
		t.Fatalf("rejected edits touched config=%v, applies=%d, err=%v", string(got) != string(before), applies, err)
	}
	if w := mutation(second, "DOMAIN%2Cexample.org%2CDIRECT", http.MethodDelete, "/api/raw-rules?index=0", ""); w.Code != 200 {
		t.Fatalf("correct positional edit: %d %s", w.Code, w.Body.String())
	}
}

func TestFailedApplyDoesNotRestoreOverExternalEdit(t *testing.T) {
	s, _, path, _ := setupTestServer(t)
	mux := http.NewServeMux()
	s.RegisterRoutes(mux)
	applies := 0
	const external = "rules:\n  - DOMAIN,external.example,DIRECT\n  - MATCH,DIRECT\n"
	s.apply = func() error {
		applies++
		if err := os.WriteFile(path, []byte(external), 0600); err != nil {
			return err
		}
		return errors.New("fixture could not apply")
	}
	listing := httptest.NewRecorder()
	mux.ServeHTTP(listing, httptest.NewRequest(http.MethodGet, "/api/local", nil))
	var listingBody struct {
		Revision string `json:"revision"`
	}
	if err := json.Unmarshal(listing.Body.Bytes(), &listingBody); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/raw-rules", strings.NewReader(`{"rule":"DOMAIN,miru.example,DIRECT"}`))
	r.Header.Set("If-Match", listingBody.Revision)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	actual, err := os.ReadFile(path)
	if w.Code != 502 || err != nil || string(actual) != external || applies != 1 {
		t.Fatalf("apply outcome: %d %s; external preserved=%v; applies=%d; err=%v", w.Code, w.Body.String(), string(actual) == external, applies, err)
	}
}

func TestBackupFailureDoesNotPublishConfiguration(t *testing.T) {
	s, _, path, _ := setupTestServer(t)
	mux := http.NewServeMux()
	s.RegisterRoutes(mux)
	s.apply = func() error { t.Error("applied without backup"); return nil }
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(path+".miru.bak", 0700); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/raw-rules", strings.NewReader(`{"rule":"DOMAIN,example.org,DIRECT"}`))
	req.Header.Set("If-Match", revisionToken(sha256.Sum256(original)))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	current, err := os.ReadFile(path)
	if w.Code != 500 || err != nil || !bytes.Equal(current, original) {
		t.Fatalf("status=%d; config changed=%v; error=%v", w.Code, !bytes.Equal(current, original), err)
	}
}

func TestRuleSnapshotPreservesIndicesOfMixedYAML(t *testing.T) {
	s, _, path, _ := setupTestServer(t)
	mux := http.NewServeMux()
	s.RegisterRoutes(mux)
	s.apply = func() error { t.Error("applying ambiguous rule positions"); return nil }
	const body = "rules:\n  - DOMAIN,first.example,DIRECT\n  - invalid: mapping\n  - MATCH,DIRECT\n"
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	local := httptest.NewRecorder()
	mux.ServeHTTP(local, httptest.NewRequest(http.MethodGet, "/api/local", nil))
	var document struct {
		Revision   string   `json:"revision"`
		Positional bool     `json:"rules_positional"`
		Rules      []string `json:"rules"`
	}
	if err := json.Unmarshal(local.Body.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	if document.Positional || !slices.Equal(document.Rules, []string{"DOMAIN,first.example,DIRECT", "", "MATCH,DIRECT"}) {
		t.Fatalf("bad rule projection: %+v", document)
	}
	req := httptest.NewRequest(http.MethodDelete, "/api/raw-rules?index=2", nil)
	req.Header.Set("If-Match", document.Revision)
	req.Header.Set(expectedRuleHeader, "MATCH%2CDIRECT")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != 400 {
		t.Fatalf("mixed YAML accepted: %d %s", w.Code, w.Body.String())
	}
	current, err := os.ReadFile(path)
	if err != nil || string(current) != body {
		t.Fatalf("source changed: %q, err=%v", current, err)
	}
}
