package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"miru/internal/config"
)

const confirmationYAML = `secret: local-test-secret
rules:
  - RULE-SET,example,DIRECT
  - MATCH,DIRECT
rule-providers:
  example:
    type: http
    behavior: domain
    format: mrs
    url: https://example.invalid/old.mrs
    path: ./example.mrs
proxy-providers:
  subscription:
    type: http
    url: https://example.invalid/proxies.yaml
`

func TestProviderConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name, method, path, body, wantError string
		reloadStatus, wantReloads           int
	}{
		{"eventual readiness", "POST", "/api/reload", "", "", 204, 1},
		{"unready on manual reload", "POST", "/api/reload", "", "apply unconfirmed", 200, 1},
		{"same name old evidence", "PUT", "/api/rules", `{"name":"example","url":"https://example.invalid/new.mrs"}`, "previous configuration restored", 204, 2},
		{"fresh same name", "PUT", "/api/rules", `{"name":"example","url":"https://example.invalid/new.mrs"}`, "", 204, 1},
		{"removal and failed recovery", "DELETE", "/api/rules?name=example&delete_file=true", "", "old file restored, recovery apply failed", 204, 4},
		{"no provider impact", "POST", "/api/raw-rules", `{"rule":"DOMAIN,example.invalid,DIRECT"}`, "", 204, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var reloads, rules, proxies atomic.Int32
			cached := time.Now().Add(-time.Hour)
			controller := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer local-test-secret" {
					t.Errorf("missing controller authorization on %s", r.URL.Path)
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				switch r.Method + " " + r.URL.Path {
				case "PUT /configs":
					if reloads.Add(1) > 1 && tc.name == "removal and failed recovery" {
						http.Error(w, "private controller message", http.StatusServiceUnavailable)
						return
					}
					w.WriteHeader(tc.reloadStatus)
				case "GET /providers/rules":
					if reloads.Load() == 0 {
						t.Error("readiness was checked before reload")
					}
					n := rules.Add(1)
					entries := map[string]any{"unrelated": map[string]any{"updatedAt": "invalid"}}
					if tc.name != "eventual readiness" || n > 1 {
						at := cached
						if tc.name == "fresh same name" || reloads.Load() > 1 {
							at = time.Now()
						}
						entries["example"] = map[string]any{"name": "example", "type": "Rule", "vehicleType": "HTTP", "behavior": "Domain", "format": "Mrs", "ruleCount": 20, "updatedAt": at}
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"providers": entries})
				case "GET /providers/proxies":
					n := proxies.Add(1)
					nodes := []map[string]string{}
					if tc.name == "eventual readiness" && n > 1 {
						nodes = append(nodes, map[string]string{"name": "node"})
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"providers": map[string]any{"subscription": map[string]any{
						"name": "subscription", "type": "Proxy", "vehicleType": "HTTP", "proxies": nodes, "updatedAt": cached,
					}}})
				default:
					t.Errorf("unexpected controller call %s %s", r.Method, r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer controller.Close()

			dir := t.TempDir()
			path := filepath.Join(dir, "config.yaml")
			cache := filepath.Join(dir, "example.mrs")
			for path, contents := range map[string]string{path: confirmationYAML, cache: "original cache"} {
				if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
					t.Fatal(err)
				}
			}
			editor, err := config.NewYAMLEditor(path)
			if err != nil {
				t.Fatal(err)
			}
			s := New(Config{Editor: editor, ConfigPath: path, RulesDir: dir, MihomoAPI: controller.URL})
			mux := http.NewServeMux()
			s.RegisterRoutes(mux)
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
			if tc.wantError == "" {
				if w.Code != http.StatusOK {
					t.Fatalf("expected success, got %d: %s", w.Code, w.Body)
				}
			} else {
				if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), tc.wantError) || strings.Contains(w.Body.String(), "private controller message") {
					t.Fatalf("expected %q, got %d: %s", tc.wantError, w.Code, w.Body)
				}
				for file, want := range map[string]string{path: confirmationYAML, cache: "original cache"} {
					if got, err := os.ReadFile(file); err != nil || string(got) != want {
						t.Fatalf("%s changed after unconfirmed apply: %q, %v", file, got, err)
					}
				}
				if tc.path == "/api/reload" {
					if _, err := os.Stat(path + ".miru.bak"); !os.IsNotExist(err) {
						t.Fatalf("manual reload created a backup: %v", err)
					}
				}
			}
			if got := int(reloads.Load()); got != tc.wantReloads {
				t.Fatalf("reloads: got %d want %d", got, tc.wantReloads)
			}
			if tc.name == "no provider impact" && (rules.Load() != 0 || proxies.Load() != 0) {
				t.Fatal("unrelated routing edit checked provider readiness")
			}
		})
	}
}

func TestProviderConfirmationDeadlineClosesResponse(t *testing.T) {
	closed := make(chan struct{})
	controller := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"providers":`))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(closed)
	}))
	defer controller.Close()
	s := New(Config{MihomoAPI: controller.URL})
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if err := s.waitForProviders(ctx, []providerCheck{{id: providerID{"rules", "stalled"}}}, time.Now()); err == nil {
		t.Fatal("stalled response confirmed apply")
	}
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("response was not canceled")
	}
}

func TestProviderConfirmationDependencies(t *testing.T) {
	read := func(source string) providerConfig {
		t.Helper()
		cfg, err := readProviderConfig([]byte(source), "nikki")
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	before := read(confirmationYAML)
	after := read(confirmationYAML + `
nikki-rules:
  - AND,((RULE-SET,example),(NETWORK,udp)),REJECT
nikki-proxy-groups:
  - name: PROXY
    type: select
    use: [subscription]
`)
	checks := providerChecks(before, after)
	if len(checks) != 2 || checks[0].id != (providerID{"proxies", "subscription"}) || checks[1].id != (providerID{"rules", "example"}) || checks[0].changed || checks[1].changed {
		t.Fatalf("unexpected routing dependencies: %+v", checks)
	}
}
