package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"miru/internal/config"
)

func TestInlineLifecycleInBothModes(t *testing.T) {
	for _, mode := range []string{"standalone", "nikki"} {
		t.Run(mode, func(t *testing.T) {
			const anchor = "DOMAIN,sample.example,DIRECT"
			const block = "AND,((RULE-SET,mine),(NETWORK,udp),(DST-PORT,443)),REJECT"
			source := "rules:\n  - " + anchor + "\n  - MATCH,DIRECT\n"
			runtime := ""
			if mode == "nikki" {
				stubNikkiSettings(t, `[null,"1",null]`, true)
				runtime = source
				source = "nikki-rules:\n  - " + anchor + "\n"
			}
			s, _, path, dir, _ := newRoutingGuardServer(t, mode, source, runtime)
			remoteCalls := 0
			ctl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/version" {
					remoteCalls++
				}
				fmt.Fprint(w, `{"version":"v1.19.32"}`)
			}))
			defer ctl.Close()
			s.mihomoAPI = ctl.URL
			applies := 0
			s.apply = func() error {
				applies++
				if mode != "nikki" {
					return nil
				}
				b, e := os.ReadFile(path)
				if e != nil {
					return e
				}
				var doc map[string]any
				if e = yaml.Unmarshal(b, &doc); e != nil {
					return e
				}
				rr, _ := doc["nikki-rules"].([]any)
				delete(doc, "nikki-rules")
				doc["rules"] = append(rr, "MATCH,DIRECT")
				b, e = yaml.Marshal(doc)
				if e != nil {
					return e
				}
				return os.WriteFile(s.effectivePath, b, 0600)
			}
			mux := http.NewServeMux()
			s.RegisterRoutes(mux)
			current := func() string { return exactRevision(t, mux) }
			const ep = "/api/inline-rulesets"
			call := func(method, path, revision string, anchor *string, body string, want int) *httptest.ResponseRecorder {
				t.Helper()
				r := httptest.NewRequest(method, path, strings.NewReader(body))
				if revision != "" {
					r.Header.Set("If-Match", revision)
				}
				if anchor != nil {
					r.Header.Set(expectedRuleHeader, url.PathEscape(*anchor))
				}
				w := httptest.NewRecorder()
				mux.ServeHTTP(w, r)
				if w.Code != want {
					t.Fatalf("%s %s => %d (%d wanted): %s", method, path, w.Code, want, w.Body.String())
				}
				return w
			}
			a := anchor
			before := current()
			data := `{"name":"mine","payload":["DOMAIN,one.example","DOMAIN,two.example"],"route":{"enabled":true,"proxy_group":"DIRECT","block_quic":true,"index":0}}`
			wrong := "MATCH,not-the-anchor"
			call("POST", ep, "", &a, data, 428)
			call("POST", ep, before, nil, data, 428)
			call("POST", ep, before, &wrong, data, 409)
			call("POST", ep, before, &a, strings.Replace(data, `"proxy_group":"DIRECT"`, `"proxy_group":"missing"`, 1), 400)
			if applies != 0 || current() != before {
				t.Fatal("guard or invalid target changed the source")
			}
			call("POST", ep, before, &a, data, 200)
			rules := func() []string {
				e, err := config.NewModeEditor(path, mode)
				if err != nil {
					t.Fatal(err)
				}
				return e.GetRules()
			}
			r := rules()
			if len(r) < 3 || !slices.Equal(r[:3], []string{block, "RULE-SET,mine,DIRECT", anchor}) {
				t.Fatalf("routed create: %q", r)
			}
			bErr := call("PUT", ep, current(), nil, `{"name":"mine","payload":["DOMAIN,fine.example","DOMAIN,bad.example,DIRECT"],"route":{"enabled":false}}`, 400)
			if !strings.Contains(bErr.Body.String(), "line 2") {
				t.Fatal(bErr.Body.String())
			}
			call("PUT", ep, before, nil, `{"name":"mine","route":{"enabled":false}}`, 409)
			if !slices.Equal(rules(), r) || applies != 1 {
				t.Fatal("failed request mutated source")
			}
			snapshot := call("GET", ep+"?name=mine", "", nil, "", 200)
			var entity struct {
				Revision string
				Payload  []string
			}
			json.Unmarshal(snapshot.Body.Bytes(), &entity)
			if entity.Revision != current() || len(entity.Payload) != 2 {
				t.Fatalf("read %s", snapshot.Body.String())
			}
			call("PUT", ep, current(), nil, `{"name":"mine","route":{"enabled":false}}`, 200)
			if v := rules(); slices.Contains(v, block) || slices.Contains(v, "RULE-SET,mine,DIRECT") || v[0] != anchor {
				t.Fatalf("disable: %v", v)
			}
			// No ruleset cache exists; inline is resolved from the published config alone.
			s.rulesDir = filepath.Join(dir, "absent")
			pp := call("POST", "/api/rules/preview", "", nil, `{"provider":"mine","limit":1}`, 200)
			var page RulePreviewResponse
			json.Unmarshal(pp.Body.Bytes(), &page)
			if page.Source != "inline" || page.Count != 2 || !slices.Equal(page.Rules, []string{"DOMAIN,one.example"}) {
				t.Fatalf("inline page %s", pp.Body.String())
			}
			exp := call("POST", "/api/rules/preview/export", "", nil, `{"provider":"mine","version":"`+page.Version+`"}`, 200)
			if exp.Body.String() != "DOMAIN,one.example\nDOMAIN,two.example\n" {
				t.Fatal(exp.Body.String())
			}
			call("PUT", ep, current(), nil, `{"name":"mine","payload":["DOMAIN,revised.example"]}`, 200)
			call("POST", "/api/rules/preview", "", nil, `{"provider":"mine","version":"`+page.Version+`"}`, 409)
			call("PUT", ep, current(), nil, `{"name":"mine","route":{"enabled":true,"proxy_group":"REJECT"}}`, 200)
			if v := rules(); len(v) < 2 || v[0] != anchor || v[1] != "RULE-SET,mine,REJECT" {
				t.Fatalf("re-enable: %v", v)
			}
			call("PUT", ep, current(), &a, `{"name":"mine","route":{"enabled":true,"index":0,"proxy_group":"REJECT","block_quic":true}}`, 200)
			if v := rules(); !slices.Equal(v[:3], []string{block, "RULE-SET,mine,REJECT", anchor}) {
				t.Fatalf("move: %v", v)
			}
			call("DELETE", ep+"?name=mine", current(), nil, "", 200)
			call("GET", ep+"?name=mine", "", nil, "", 404)
			if v := rules(); v[0] != anchor || slices.Contains(v, block) || slices.Contains(v, "RULE-SET,mine,REJECT") {
				t.Fatalf("delete: %v", v)
			}
			if remoteCalls != 0 {
				t.Fatalf("unexpected fetches: %d", remoteCalls)
			}
		})
	}
}

// Lists may safely reject a named retarget when there are duplicates. Routes
// still lets the operator select one exact inline row, preserving its siblings.
func TestInlineExactRouteEditorLeavesPayloadAndSibling(t *testing.T) {
	const source = `rule-providers:
  mine: {type: inline, behavior: classical, payload: ["DOMAIN,test.example"]}
rules:
  - RULE-SET,mine,DIRECT
  - RULE-SET,mine,REJECT,src
  - MATCH,DIRECT
`
	s, _, path, _, _ := newRoutingGuardServer(t, "standalone", source, "")
	mux := http.NewServeMux()
	s.RegisterRoutes(mux)
	current := func() string { return exactRevision(t, mux) }
	const second = "RULE-SET,mine,REJECT,src"
	exactEdit(t, mux, current(), second, `{"name":"mine","route_index":1,"proxy_group":"GLOBAL"}`, 200)
	ed, err := config.NewModeEditor(path, "standalone")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ed.GetRules(), []string{"RULE-SET,mine,DIRECT", "RULE-SET,mine,GLOBAL,src", "MATCH,DIRECT"}) || !slices.Equal(ed.GetRuleProviders()[0].Payload, []string{"DOMAIN,test.example"}) {
		t.Fatalf("unexpected result %q %+v", ed.GetRules(), ed.GetRuleProviders())
	}
	revision := current()
	exactEdit(t, mux, revision, "RULE-SET,mine,GLOBAL,src", `{"name":"mine","route_index":1,"proxy_group":"REJECT","format":"yaml"}`, 400)
	if current() != revision {
		t.Fatal("inline source patch changed config")
	}
}
