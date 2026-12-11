package server

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"miru/internal/config"
)

func (s *Server) routingTargets() []string {
	targets := s.editor.GetDiscoveredProxies()
	if s.mode == "nikki" && s.effectivePath != "" {
		if effective, err := config.NewYAMLEditor(s.effectivePath); err == nil {
			for _, v := range effective.GetDiscoveredProxies() {
				if !slices.Contains(targets, v) {
					targets = append(targets, v)
				}
			}
		}
	}
	return slices.DeleteFunc(targets, func(v string) bool { return strings.ContainsAny(v, ",\r\n") })
}

// Serialize edits and reload, and do not return a success response before
// applying the persisted config. Reads see the latest source, not stale AST.
func (s *Server) guard(next http.HandlerFunc) http.HandlerFunc {
	return s.guardConfig(next, false)
}

func (s *Server) guardMutation(next http.HandlerFunc) http.HandlerFunc {
	return s.guardConfig(next, true)
}

func (s *Server) guardConfig(next http.HandlerFunc, mutation bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.txMu.Lock()
		defer s.txMu.Unlock()
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			if s.editor != nil {
				if err := s.editor.ReloadFromDisk(); err != nil {
					writeError(w, 500, "Cannot read configuration")
					return
				}
			}
			next(w, r)
			return
		}
		if r.URL.Path == "/api/reload" {
			next(w, r)
			return
		}
		if s.editor == nil {
			next(w, r)
			return
		}
		if mutation {
			if err := s.preflightNikki(r.Context()); err != nil {
				writeError(w, http.StatusConflict, err.Error())
				return
			}
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		before, err := os.ReadFile(s.configPath)
		if err != nil {
			writeError(w, 500, "Cannot read configuration")
			return
		}
		if err = s.editor.ReloadFromDisk(); err != nil {
			writeError(w, 500, "Cannot read configuration")
			return
		}
		s.pendingDeletes = nil
		defer func() { s.pendingDeletes = nil }()
		rec := httptest.NewRecorder()
		var staged []byte
		var stagedSet, wrote bool
		if mutation {
			s.editor.SetSaveSink(func(data []byte) error {
				staged = append([]byte(nil), data...)
				stagedSet = true
				return nil
			})
			defer s.editor.SetSaveSink(nil)
		}
		next(rec, r)
		if mutation {
			s.editor.SetSaveSink(nil)
		}

		after := before
		readErr := error(nil)
		if mutation && stagedSet {
			after = staged
		} else {
			after, readErr = os.ReadFile(s.configPath)
		}
		if mutation && rec.Code < 400 && readErr == nil && !bytes.Equal(before, after) {
			// A non-staged handler has already replaced the file.
			wrote = !stagedSet
			if err := s.validateRoutingMutation(before, after); err != nil {
				rec = httptest.NewRecorder()
				writeRoutingValidationError(rec, err)
			} else if stagedSet {
				// Publish only after validation; rejected candidates never touch
				// the file, backup or apply.
				if writeErr := config.AtomicBytes(s.configPath, after); writeErr != nil {
					rec = httptest.NewRecorder()
					writeError(rec, 500, "Cannot write configuration")
					readErr = writeErr
				} else {
					wrote = true
				}
			}
		}
		if rec.Code >= 400 || readErr != nil {
			if wrote || (readErr != nil && !stagedSet) {
				err = s.editor.Restore(before)
			} else {
				err = s.editor.ReloadFromDisk()
			}
			if err != nil {
				writeError(w, 500, "Restore failed")
				return
			}
			if readErr != nil {
				writeError(w, 500, "Cannot read configuration")
				return
			}
		} else if !bytes.Equal(before, after) {
			var checks, recoveryChecks []providerCheck
			if mutation {
				var old, next providerConfig
				if old, err = readProviderConfig(before, s.mode); err == nil {
					if next, err = readProviderConfig(after, s.mode); err == nil {
						checks = providerChecks(old, next)
						recoveryChecks = providerChecks(next, old)
					}
				}
			}
			if err == nil {
				if err = config.AtomicBytes(s.configPath+".miru.bak", before); err == nil {
					err = s.applyAndConfirm(checks)
				}
			}
			if err != nil {
				if restoreErr := s.editor.Restore(before); restoreErr != nil {
					writeError(w, 500, "Apply failed; restore failed")
					return
				}
				if restoreErr := s.applyAndConfirm(recoveryChecks); restoreErr != nil {
					writeError(w, 502, "Apply failed; old file restored, recovery apply failed")
					return
				}
				writeError(w, 502, "Apply failed; previous configuration restored")
				return
			}
			for _, key := range s.pendingDeletes {
				if err := s.removeRuleCacheKey(key); err != nil {
					log.Printf("Cache removal: %v", err)
				}
			}
		}
		for k, vals := range rec.Header() {
			for _, v := range vals {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
	}
}

func (s *Server) restartNikki() error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, "/etc/init.d/nikki", "restart").Run(); err != nil {
		return fmt.Errorf("Nikki restart failed: %w", err)
	}
	for {
		if s.CheckMihomo(ctx).Alive {
			if eff, err := config.NewYAMLEditor(s.effectivePath); err == nil {
				ok := true
				want := s.editor.GetRules()
				got := eff.GetRules()
				if len(got) < len(want) || !slices.Equal(got[:len(want)], want) {
					ok = false
				}
				for _, g := range s.editor.GetProxyGroupEntries() {
					if !slices.Contains(eff.GetProxyGroups(), g.Name) {
						ok = false
					}
				}
				for _, p := range s.editor.GetRuleProviders() {
					found := false
					for _, actual := range eff.GetRuleProviders() {
						if actual.Name == p.Name && actual.URL == p.URL && actual.Behavior == p.Behavior && actual.Format == p.Format {
							found = true
							break
						}
					}
					if !found {
						ok = false
					}
				}
				if ok {
					return nil
				}
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("Nikki did not come up with expected rules")
		case <-time.After(time.Second):
		}
	}
}
