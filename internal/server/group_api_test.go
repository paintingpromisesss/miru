package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestProxyGroupRequestPresenceAndRelay(t *testing.T) {
	_, mux, path, _ := setupTestServer(t)
	const endpoint = "/api/proxy-groups"
	readConfig := func() string {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	request := func(method, body string, want int) {
		t.Helper()
		r := httptest.NewRequest(method, endpoint, strings.NewReader(body))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d, want %d: %s", method, body, w.Code, want, w.Body.String())
		}
	}
	request(http.MethodPost, `{"name":"Fallback","type":"fallback","proxies":["PROXY","DIRECT"],"use":["offline"]}`, 200)
	before := readConfig()
	if strings.Contains(before, "tolerance:") {
		t.Fatalf("unexpected default tolerance:\n%s", before)
	}
	request(http.MethodPut, `{"old_name":"Fallback","name":null,"proxies":null}`, 200)
	request(http.MethodPut, `{"old_name":"Fallback","type":"ReLaY"}`, 400)
	request(http.MethodPost, `{"name":"Chain","type":" relay "}`, 400)
	if got := readConfig(); got != before {
		t.Fatalf("unchanged/rejected patches changed source:\n%s", got)
	}
	request(http.MethodPut, `{"old_name":"Fallback","use":[],"tolerance":0}`, 200)
	got := readConfig()
	for _, want := range []string{"- PROXY\n", "use: []", "tolerance: 0"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "offline") || strings.Count(got, "tolerance:") != 1 {
		t.Fatalf("unexpected patch output:\n%s", got)
	}
}
