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

	"miru/internal/config"
)

func TestNikkiHotStrategyAllowlist(t *testing.T) {
	before := []byte("rules: [\"MATCH,DIRECT\"]\n")
	for _, case_ := range []struct{ profile, method string }{
		{"rules: [\"DOMAIN,test.invalid,DIRECT\",\"MATCH,DIRECT\"]\n", "nikki_hot_reload"},
		{"rules: [\"MATCH,DIRECT\"]\nport: 7890\n", "nikki_restart"},
		{"rules: [\"MATCH,DIRECT\"]\ndns: {enable: true}\n", "nikki_restart"},
		{"rules: [\"MATCH,DIRECT\"]\nlisteners: []\n", "nikki_restart"},
		{"rules: [\"MATCH,DIRECT\"]\nsub-rules: {extra: []}\n", "nikki_restart"},
		{"# only a comment\nrules: [\"MATCH,DIRECT\"]\n", "unchanged"},
	} {
		got, _, err := classifyNikkiApply(before, []byte(case_.profile))
		if err != nil || got != case_.method {
			t.Errorf("%q => %q, %v", case_.profile, got, err)
		}
	}
}

func TestHotReloadAndSingleFallback(t *testing.T) {
	for _, fail := range []bool{false, true} {
		title := "success"
		if fail {
			title = "fallback"
		}
		t.Run(title, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "ucode"), []byte("#!/bin/sh\nprintf '%s' '[\"0\",\"0\",\"0\",\"0\",\"0\",\"\",\"\"]'\n"), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir)
			effective := filepath.Join(dir, "runtime.yaml")
			src := filepath.Join(dir, "mixin.yaml")
			oldEditable := []byte("nikki-rules: []\n")
			newEditable := []byte("nikki-rules: [\"DOMAIN,one.example,DIRECT\"]\n")
			oldRuntime := []byte("rules: [\"MATCH,DIRECT\"]\n")
			newRuntime := []byte("rules: [\"DOMAIN,one.example,DIRECT\",\"MATCH,DIRECT\"]\n")
			for name, data := range map[string][]byte{src: newEditable, effective: oldRuntime} {
				if err := os.WriteFile(name, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			var attempts atomic.Int32
			ctl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/configs":
					if r.Method != http.MethodPut || r.URL.Query().Get("force") != "false" {
						t.Errorf("hot method: %s %s", r.Method, r.URL)
					}
					var body map[string]string
					if json.NewDecoder(r.Body).Decode(&body) != nil || body["path"] != effective {
						t.Errorf("wrong candidate body %v", body)
					}
					if err := verifyCurrentFile(effective, newRuntime); err != nil {
						t.Errorf("validated profile not yet on disk: %v", err)
					}
					attempts.Add(1)
					if fail {
						w.WriteHeader(500)
					} else {
						w.WriteHeader(204)
					}
				case "/version":
					w.Write([]byte(`{"version":"v1.19.32"}`))
				case "/rules":
					w.Write([]byte(`{"rules":[{"type":"Domain","payload":"one.example","proxy":"DIRECT"},{"type":"Match","proxy":"DIRECT"}]}`))
				default:
					http.NotFound(w, r)
				}
			}))
			defer ctl.Close()
			ed, err := config.NewModeEditor(src, "nikki")
			if err != nil {
				t.Fatal(err)
			}
			s := New(Config{Editor: ed, Mode: "nikki", ConfigPath: src, EffectivePath: effective, MihomoAPI: ctl.URL})
			restarts := 0
			s.restartService = func(context.Context) error { restarts++; return nil }
			witness := func(context.Context) (nikkiRuntimeStamp, error) {
				return nikkiRuntimeStamp{pid: 42, started: "fixture"}, nil
			}
			plan := &nikkiApplyPlan{candidate: nikkiCandidate{previous: oldRuntime, next: newRuntime}, method: "nikki_hot_reload", reason: "routing_only", observe: witness}
			op := s.beginOperation(http.Header{}, "mutation")
			if err := s.executePreparedApply(plan, nil, oldEditable, newEditable, op); err != nil {
				t.Fatal(err)
			}
			op.finish(200)
			trace := op.snapshot()
			if fail && (trace.Fallback != "succeeded" || trace.FirstFailure == nil || trace.FirstFailure.Stage != "controller" || trace.Status != "succeeded") {
				t.Fatalf("fallback evidence: %+v", trace)
			}

			wantRestart := 0
			if fail {
				wantRestart = 1
			}
			if attempts.Load() != 1 || restarts != wantRestart || plan.fallback != fail {
				t.Errorf("PUTs=%d restarts=%d fallback=%v", attempts.Load(), restarts, plan.fallback)
			}
			if err := verifyCurrentFile(effective, newRuntime); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestNikkiRollbackKeepsExternalRuntimeRevision(t *testing.T) {
	s, _, _, _ := setupTestServer(t)
	s.effectivePath = filepath.Join(t.TempDir(), "runtime.yaml")
	old := []byte("rules: [\"MATCH,DIRECT\"]\n")
	new := []byte("rules: [\"DOMAIN,example.org,DIRECT\",\"MATCH,DIRECT\"]\n")
	ext := []byte("rules: [\"DOMAIN,external.example,DIRECT\",\"MATCH,DIRECT\"]\n")
	p := &nikkiApplyPlan{candidate: nikkiCandidate{previous: old, next: new}, runtimeTouched: true}
	applied := 0
	s.apply = func() error { applied++; return nil }
	if err := os.WriteFile(s.effectivePath, ext, 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.recoverPreparedApply(p, nil, new, old); err == nil || !strings.Contains(err.Error(), "separate") {
		t.Fatalf("external write accepted for rollback: %v", err)
	}
	if applied != 0 {
		t.Fatal("did not preserve externally applied state")
	}
	if err := verifyCurrentFile(s.effectivePath, ext); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.effectivePath, new, 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.recoverPreparedApply(p, nil, new, old); err != nil {
		t.Fatal(err)
	}
	if applied != 1 {
		t.Fatalf("applied=%d", applied)
	}
	if err := verifyCurrentFile(s.effectivePath, old); err != nil {
		t.Fatal(err)
	}
}

func TestNikkiFirewallDigestIgnoresCountersButNotRuleIdentity(t *testing.T) {
	get := func(input string) [32]byte {
		t.Helper()
		d, err := stableNftDigest([]byte(input))
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	a := get(`{"nftables":[{"rule":{"handle":1,"expr":[{"counter":{"packets":1,"bytes":42}}]}}]}`)
	b := get(`{"nftables":[{"rule":{"handle":1,"expr":[{"counter":{"packets":2,"bytes":84}}]}}]}`)
	c := get(`{"nftables":[{"rule":{"handle":2,"expr":[{"counter":{"packets":2,"bytes":84}}]}}]}`)
	if a != b || a == c {
		t.Fatal("unexpected firewall identity comparison")
	}
}
