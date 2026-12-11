package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Exercise the JSON edit boundary and the YAML that actually reaches apply.
func TestAdvancedGroupForms(t *testing.T) {
	_, mux, path, _ := setupTestServer(t)
	send := func(t *testing.T, method, endpoint, body string, status int) {
		t.Helper()
		w := requestJSON(t, mux, method, endpoint, []byte(body))
		if w.Code != status {
			t.Fatalf("%s %s: %d want %d: %s", method, endpoint, w.Code, status, w.Body.String())
		}
	}
	read := func(t *testing.T) []byte {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	const groups = "/api/proxy-groups"
	for _, tc := range []struct{ name, endpoint string }{
		{"Group", groups}, {"Provider", "/api/proxy-providers"},
	} {
		t.Run(tc.name+"Patterns", func(t *testing.T) {
			filter := "(?i)^hk`^(?!old)node"
			options := map[string]any{"name": "Pattern" + tc.name, "filter": filter}
			if tc.endpoint == groups {
				options["proxies"] = []string{"DIRECT"}
			} else {
				options["url"] = "https://example.org/stable"
			}
			body, _ := json.Marshal(options)
			send(t, http.MethodPost, tc.endpoint, string(body), 200)
			for _, field := range []string{"filter", "exclude_filter"} {
				before := read(t)
				patch, _ := json.Marshal(map[string]string{"old_name": "Pattern" + tc.name, field: "valid`["})
				send(t, http.MethodPut, tc.endpoint, string(patch), 400)
				if !bytes.Equal(before, read(t)) {
					t.Fatal("invalid regex changed source")
				}
			}
		})
	}
	t.Run("RoundTripAndClear", func(t *testing.T) {
		send(t, http.MethodPost, groups, `{"name":"Bal","type":"load-balance","strategy":"sticky-sessions","include_all":true,"include_all_proxies":false,"include_all_providers":true,"filter":"keep-first","exclude_filter":"(?i)skip"}`, 200)
		cfg := string(read(t))
		for _, want := range []string{"strategy: sticky-sessions", "include-all: true", "include-all-proxies: false", "include-all-providers: true"} {
			if !strings.Contains(cfg, want) {
				t.Errorf("missing YAML %q", want)
			}
		}
		w := requestJSON(t, mux, http.MethodGet, "/api/local", nil)
		var local struct {
			Groups []map[string]any `json:"proxy_group_entries"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &local); err != nil {
			t.Fatal(err)
		}
		var row map[string]any
		for _, g := range local.Groups {
			if g["name"] == "Bal" {
				row = g
			}
		}
		if row["include_all"] != true || row["include_all_proxies"] != false || row["include_all_providers"] != true || row["strategy"] != "sticky-sessions" {
			t.Errorf("wrong readback: %v", row)
		}
		before := read(t)
		send(t, http.MethodPut, groups, `{"old_name":"Bal","filter":null}`, 200)
		if !bytes.Equal(before, read(t)) {
			t.Fatal("null rewrote YAML")
		}
		send(t, http.MethodPut, groups, `{"old_name":"Bal","filter":"","include_all":false}`, 200)
		cfg = string(read(t))
		if strings.Contains(cfg, "keep-first") || strings.Contains(cfg, "filter: \"\"") || !strings.Contains(cfg, "include-all: false") || !strings.Contains(cfg, "(?i)skip") {
			t.Errorf("failed to clear only the requested field: %s", cfg)
		}
	})
}

// Opt in to checking the edited YAML against a locally supplied, trusted core.
// This only parses a disposable fixture; it does not start a controller or listener.
func TestAdvancedGroupMihomoConfig(t *testing.T) {
	binary := os.Getenv("MIRU_TEST_MIHOMO")
	if binary == "" {
		t.Skip("set MIRU_TEST_MIHOMO to an absolute path to the supported core")
	}
	_, mux, path, _ := setupTestServer(t)
	group := map[string]any{
		"name": "Balance", "type": "load-balance", "strategy": "sticky-sessions",
		"proxies": []string{"DIRECT"}, "include_all": true,
		"filter": "(?i)^hk`^(?!old)node", "exclude_filter": "(?i)private",
	}
	body, err := json.Marshal(group)
	if err != nil {
		t.Fatal(err)
	}
	if w := requestJSON(t, mux, http.MethodPost, "/api/proxy-groups", body); w.Code != http.StatusOK {
		t.Fatalf("creating group: %d %s", w.Code, w.Body.String())
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, binary, "-t", "-d", t.TempDir(), "-f", path).CombinedOutput(); err != nil {
		t.Fatalf("Mihomo configuration check: %v: %s", err, out)
	}
}
