package server

import (
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"miru/internal/config"
)

func TestInlineRulesetStoredWithoutExternalSource(t *testing.T) {
	s, _, path, _ := setupTestServer(t)
	var version atomic.Value
	version.Store("v1.19.32")
	ctl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"version": version.Load().(string)})
	}))
	defer ctl.Close()
	s.mihomoAPI = ctl.URL
	mux := http.NewServeMux()
	s.RegisterRoutes(mux)
	call := func(method, uri, body string) *httptest.ResponseRecorder {
		t.Helper()
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, uri, strings.NewReader(body))
		if method != http.MethodGet {
			req.Header.Set("If-Match", revisionToken(sha256.Sum256(source)))
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}
	data := `{"name":"mine","payload":["DOMAIN,example.org","IP-CIDR,192.0.2.0/24,no-resolve"]}`
	version.Store("v1.19.0")
	if w := call(http.MethodPost, "/api/inline-rulesets", data); w.Code != 409 {
		t.Fatalf("old version: %d %s", w.Code, w.Body.String())
	}
	version.Store("v1.19.32")
	applies := 0
	s.apply = func() error { applies++; return nil }
	if w := call(http.MethodPost, "/api/inline-rulesets", `{"name":"mine","payload":["DOMAIN,example.org","DOMAIN,example.com,DIRECT"]}`); w.Code != 400 || !strings.Contains(w.Body.String(), "line 2") {
		t.Fatalf("wrong row diagnostic: %d %s", w.Code, w.Body.String())
	}
	if w := call(http.MethodPost, "/api/inline-rulesets", data); w.Code != 200 {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"type: inline", "behavior: classical", "payload:", "DOMAIN,example.org"} {
		if !strings.Contains(string(written), value) {
			t.Errorf("missing %q in %s", value, written)
		}
	}
	for _, value := range []string{"url:", "path:", "interval:", "format:"} {
		if strings.Contains(string(written), value) {
			t.Errorf("unexpected key %q", value)
		}
	}
	if w := call(http.MethodGet, "/api/inline-rulesets?name=mine", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "no-resolve") {
		t.Fatalf("read: %d %s", w.Code, w.Body.String())
	}
	if w := call(http.MethodPut, "/api/inline-rulesets", `{"name":"mine","payload":["DOMAIN-SUFFIX,example.net"]}`); w.Code != 200 {
		t.Fatalf("update: %d %s", w.Code, w.Body.String())
	}
	if w := call(http.MethodDelete, "/api/inline-rulesets?name=mine", ""); w.Code != 200 {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	if applies != 3 {
		t.Fatalf("apply count: %d", applies)
	}
}

func TestInlineProviderRequiresExpectedRuleCount(t *testing.T) {
	now := time.Now()
	check := providerCheck{id: providerID{"rules", "example"}, def: map[string]any{"type": "inline", "behavior": "classical", "payload": []any{"DOMAIN,example.org", "DOMAIN,example.net"}}}
	result := func(n int, payload []string) bool {
		raw, _ := json.Marshal(map[string]any{"name": "example", "type": "Rule", "behavior": "Classical", "vehicleType": "Inline", "updatedAt": now, "ruleCount": n, "payload": payload})
		return check.confirmed(map[string]json.RawMessage{"example": raw}, now)
	}
	rows := []string{"DOMAIN,example.org", "DOMAIN,example.net"}
	if result(1, rows) || result(3, rows) || !result(2, rows) || result(2, []string{rows[0], "DOMAIN,stale.example"}) || result(2, nil) {
		t.Fatal("inline confirmation must match exact count")
	}
}

func TestInlineRuleSyntax(t *testing.T) {
	for _, row := range []string{"MATCH", "RULE-SET,other", "SUB-RULE,other", "DOMAIN,test.example,DIRECT", "IP-CIDR,not-an-ip/24", "AND,((DOMAIN,test.example),(MATCH))", "DST-PORT,70000"} {
		if err := config.ValidateInlinePayload([]string{row}); err == nil {
			t.Errorf("accepted %q", row)
		}
	}
	for _, row := range []string{"DOMAIN,test.example", "DOMAIN-SUFFIX,example.org", "IP-CIDR6,2001:db8::/32,no-resolve", "DST-PORT,443", "AND,((DOMAIN,test.example),(NETWORK,tcp))"} {
		if err := config.ValidateInlinePayload([]string{row}); err != nil {
			t.Errorf("rejected %q: %v", row, err)
		}
	}
}

func TestInlineConfigOnMihomo(t *testing.T) {
	binary := os.Getenv("MIRU_TEST_MIHOMO")
	if binary == "" {
		t.Skip("MIRU_TEST_MIHOMO not set")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	source := "mode: rule\ngeo-auto-update: false\nrules: [\"RULE-SET,mine,DIRECT\", \"MATCH,DIRECT\"]\n"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	editor, err := config.NewYAMLEditor(path)
	if err != nil {
		t.Fatal(err)
	}
	payload := []string{"DOMAIN,test.example", "IP-CIDR6,2001:db8::/32,no-resolve", "AND,((DOMAIN,test.example),(NETWORK,tcp))"}
	if err = editor.StoreInlineRuleset("mine", payload, true); err != nil {
		t.Fatal(err)
	}
	if err = editor.Save(); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), binary, "-t", "-d", dir, "-f", path).CombinedOutput()
	if err != nil || strings.Contains(string(out), "parse classical rule") {
		t.Fatalf("Mihomo rejected stored rules: %s (%v)", out, err)
	}
}
