package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"time"

	"miru/internal/config"
)

func (s *Server) routingTargets() []string {
	if snap := s.published.Load(); snap != nil {
		return snap.targets
	}
	return nil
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
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			next(w, r)
			return
		}
		rec := httptest.NewRecorder()
		s.txMu.Lock()
		func() {
			defer s.txMu.Unlock()
			kind := "mutation"
			if r.URL.Path == "/api/reload" {
				kind = "manual_reload"
			}
			op := s.beginOperation(rec.Header(), kind)
			s.runConfigTransaction(rec, r.WithContext(operationContext(r.Context(), op)), next, mutation)
			op.finish(rec.Code)
		}()
		sendRecorded(w, rec)
	}
}

func sendRecorded(w http.ResponseWriter, rec *httptest.ResponseRecorder) {
	for k, vals := range rec.Header() {
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(rec.Code)
	_, _ = w.Write(rec.Body.Bytes())
}

func (s *Server) runConfigTransaction(w http.ResponseWriter, r *http.Request, next http.HandlerFunc, mutation bool) {
	// Runtime-only provider updates share this gate with configuration apply,
	// never the editor or writer transaction itself.
	s.manual.runtime.Lock()
	defer s.manual.runtime.Unlock()
	op := operationFrom(r.Context())
	if r.Context().Err() != nil {
		op.failure("request_rejected")
		writeError(w, http.StatusRequestTimeout, "Request canceled before commit")
		return
	}
	s.snapshotMu.Lock()
	snap, snapErr := s.refreshSnapshotLocked()
	if snapErr == nil {
		s.editing = true
	}
	s.snapshotMu.Unlock()
	if snapErr == nil && snap != nil {
		op.revisionDigest(snap.sourceDigest)
	}
	if snapErr != nil {
		op.failAt("validate", "invalid_profile")
		writeError(w, 500, "Cannot read configuration")
		return
	}
	defer func() {
		s.snapshotMu.Lock()
		defer s.snapshotMu.Unlock()
		_, _ = s.refreshSnapshotLocked()
		s.editing = false
	}()
	if !mutation || s.editor == nil {
		next(w, r)
		return
	}
	op.step("revision")
	before, err := os.ReadFile(s.configPath)
	if err != nil {
		writeError(w, 500, "Cannot read configuration")
		return
	}
	op.revisionBytes(before)
	if !requireRevision(w, r, before) {
		op.failure("revision_conflict")
		return
	}
	if err = s.editor.ResetDocument(before); err != nil {
		writeError(w, 500, "Cannot read configuration")
		return
	}
	op.step("preflight")
	if err = s.preflightNikki(r.Context()); err != nil {
		op.failure("uci_conflict")
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	s.pendingDeletes = nil
	defer func() { s.pendingDeletes = nil }()
	rec := httptest.NewRecorder()
	op.step("candidate")
	var candidate []byte
	s.editor.SetSaveSink(func(data []byte) error { candidate = append([]byte(nil), data...); return nil })
	func() { defer s.editor.SetSaveSink(nil); next(rec, r) }()
	if rec.Code >= 400 || candidate == nil || bytes.Equal(before, candidate) || r.Context().Err() != nil {
		if rec.Code >= 400 || r.Context().Err() != nil {
			op.failure("request_rejected")
		} else {
			op.selection("unchanged", "unchanged")
			op.provider("not_needed")
		}
		if err := s.editor.ResetDocument(before); err != nil {
			writeError(w, 500, "Could not reset configuration editor")
			return
		}
		if r.Context().Err() != nil {
			writeError(w, http.StatusRequestTimeout, "Request canceled before commit")
			return
		}
		sendRecorded(w, rec)
		return
	}
	op.revisionBytes(candidate)
	op.step("validate")
	if err := s.validateRoutingMutation(before, candidate); err != nil {
		op.failure("invalid_profile")
		_ = s.editor.ResetDocument(before)
		writeRoutingValidationError(w, err)
		return
	}
	oldProviders, oldErr := readProviderConfig(before, s.mode)
	newProviders, newErr := readProviderConfig(candidate, s.mode)
	if oldErr != nil || newErr != nil {
		op.failure("invalid_profile")
		_ = s.editor.ResetDocument(before)
		writeError(w, 400, "Cannot validate configuration providers")
		return
	}
	op.step("candidate")
	plan, prepErr := s.prepareNikkiApply(r.Context(), before, candidate)
	if prepErr != nil {
		op.failure("invalid_profile")
		_ = s.editor.ResetDocument(before)
		writeError(w, http.StatusConflict, prepErr.Error())
		return
	}
	if plan != nil {
		op.selection(plan.method, plan.reason)
	}
	op.step("save")
	if err := config.AtomicBytesIf(s.configPath, candidate, func() error {
		if err := r.Context().Err(); err != nil {
			return err
		}
		if err := verifyCurrentFile(s.configPath, before); err != nil {
			return err
		}
		if err := config.WritePrivateBackup(s.configPath+".miru.bak", before); err != nil {
			return err
		}
		if err := r.Context().Err(); err != nil {
			return err
		}
		return verifyCurrentFile(s.configPath, before)
	}); err != nil {
		_ = s.editor.ResetDocument(before)
		if errors.Is(err, errSourceChanged) {
			op.failure("source_changed")
			revisionConflict(w)
			return
		}
		if r.Context().Err() != nil {
			writeError(w, http.StatusRequestTimeout, "Request canceled before commit")
			return
		}
		op.failure("publication_failed")
		writeError(w, 500, "Cannot publish configuration and recovery backup")
		return
	}
	checks := providerChecks(oldProviders, newProviders)
	if err := s.executePreparedApply(plan, checks, before, candidate, op); err != nil {
		setApplyFailure(w.Header(), err)
		setNikkiApplyMethod(w.Header(), plan)
		// If a lower layer failed without its own stage-specific classification,
		// preserve that point before moving into recovery.
		op.firstFailureIfMissing("operation_failed")
		op.step("restore")
		op.rollback("attempted")
		restoreErr := s.editor.RestoreIf(before, func() error { return verifyCurrentFile(s.configPath, candidate) })
		if errors.Is(restoreErr, errSourceChanged) {
			op.rollback("skipped_newer_revision")
			writeError(w, 502, "Apply failed; a newer configuration was left unchanged")
			return
		}
		if restoreErr != nil {
			op.rollback("failed")
			writeError(w, 500, "Apply failed; restore failed")
			return
		}
		op.step("recovery")
		if restoreErr = s.recoverPreparedApply(plan, providerChecks(newProviders, oldProviders), candidate, before, op); restoreErr != nil {
			op.rollback("failed")
			writeError(w, 502, "Apply failed; old file restored, recovery apply failed")
			return
		}
		op.rollback("succeeded")
		writeError(w, 502, "Apply failed; previous configuration restored")
		return
	}
	if err := verifyCurrentFile(s.configPath, candidate); err != nil {
		op.failAt("revision", "source_changed")
		revisionConflict(w)
		return
	}
	if plan == nil || plan.method != "unchanged" {
		setApplyEvidence(rec.Header(), len(checks))
	} else {
		rec.Header().Set(savedHeader, "yes")
	}
	setNikkiApplyMethod(rec.Header(), plan)
	for _, key := range s.pendingDeletes {
		if err := s.removeRuleCacheKey(key); err != nil {
			log.Print("Rule cache removal failed after apply")
		}
	}
	sendRecorded(w, rec)
}

func (s *Server) restartNikki(parent context.Context) error {
	ctx, cancel := context.WithTimeout(parent, 60*time.Second)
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
