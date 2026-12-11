package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	"miru/internal/config"
)

func TestRawRuleScalarRoundTrip(t *testing.T) {
	s, mux, path, _ := setupTestServer(t)
	const nested = "  AND,((RULE-SET,Shared),\r\n (OR,((NETWORK,udp),(DST-PORT,443)))),DIRECT,src  "
	const opaque = "  FUTURE-RULE,one,(two,three),DIRECT,extra  "
	// Quote both scalars: commas inside a flow sequence are YAML delimiters.
	source := "# retain formatting\nrules: [" + strconv.Quote(nested) + `, "MATCH,DIRECT"]` + "\n"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	applyCalls := 0
	s.apply = func() error { applyCalls++; return nil }
	request := func(method string, idx int, rule string, want int) {
		t.Helper()
		body, err := json.Marshal(map[string]any{"index": idx, "rule": rule})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, "/api/raw-rules", strings.NewReader(string(body)))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %q: %d, want %d: %s", method, rule, w.Code, want, w.Body.String())
		}
	}
	request(http.MethodPut, 0, nested, http.StatusOK)
	b, err := os.ReadFile(path)
	if err != nil || string(b) != source || applyCalls != 0 {
		t.Fatalf("no-op: bytes=%q apply=%d err=%v", b, applyCalls, err)
	}
	if _, err := os.Stat(path + ".miru.bak"); !os.IsNotExist(err) {
		t.Fatalf("no-op left a backup: %v", err)
	}
	request(http.MethodPut, 0, " \t\n", http.StatusBadRequest)
	request(http.MethodPost, 0, opaque, http.StatusOK)
	request(http.MethodPut, 1, nested+"x \n", http.StatusOK)
	reloaded, err := config.NewYAMLEditor(path)
	if err != nil {
		t.Fatal(err)
	}
	if rules := reloaded.GetRules(); len(rules) != 3 || rules[0] != opaque || rules[1] != nested+"x \n" || applyCalls != 2 {
		t.Fatalf("raw round-trip: rules=%q apply=%d", rules, applyCalls)
	}
}
