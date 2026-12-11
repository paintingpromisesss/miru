package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// Closed vocabularies: a caller accidentally passing an error string, a provider
// name, an address or YAML cannot put it into traces or structured logs.
const (
	opKinds        = "|mutation|manual_reload|provider_refresh|"
	opMethods      = "|standalone_reload|nikki_hot_reload|nikki_restart|unchanged|provider_put|"
	opReasons      = "|standalone|manual_request|routing_only|outside_allowlist|unchanged|runtime_evidence_unavailable|controller_not_local|provider_only|"
	opStages       = "|request|revision|preflight|candidate|validate|save|controller|generated_profile|active_routing|firewall|providers|fallback|restore|recovery|complete|"
	opErrors       = "|revision_conflict|request_rejected|uci_conflict|invalid_profile|source_unavailable|publication_failed|controller_unavailable|generated_mismatch|active_mismatch|firewall_unconfirmed|provider_unready|hot_reload_failed|restart_failed|recovery_failed|source_changed|operation_failed|"
	outcomeStates  = "|not_needed|attempted|succeeded|failed|skipped_newer_revision|"
	providerStates = "|not_checked|checking|ready|not_needed|unconfirmed|"
)

func safeEnum(s, set string) string {
	if s != "" && len(s) <= 40 && !strings.Contains(s, "|") && strings.Contains(set, "|"+s+"|") {
		return s
	}
	return "unknown"
}

type traceFailure struct {
	Stage string `json:"stage"`
	Code  string `json:"code"`
}
type traceEvent struct {
	Seq        int    `json:"seq"`
	Event      string `json:"event"`
	Stage      string `json:"stage"`
	Value      string `json:"value,omitempty"`
	ElapsedMS  int64  `json:"elapsed_ms"`
	DurationMS int64  `json:"duration_ms"`
}
type operationTrace struct {
	ID                string        `json:"id"`
	Kind              string        `json:"kind"`
	Revision          string        `json:"revision,omitempty"`
	Method            string        `json:"method"`
	Reason            string        `json:"reason"`
	Stage             string        `json:"stage"`
	Status            string        `json:"status"`
	Providers         string        `json:"providers"`
	Fallback          string        `json:"fallback"`
	Rollback          string        `json:"rollback"`
	ElapsedMS         int64         `json:"elapsed_ms"`
	RecoveryProviders string        `json:"recovery_providers,omitempty"`
	FirstFailure      *traceFailure `json:"first_failure,omitempty"`
	Events            []traceEvent  `json:"events"`
}
type applyOperation struct {
	mu               sync.Mutex
	trace            operationTrace
	seq              int
	started, entered time.Time
	logger           *slog.Logger
}
type operationStore struct {
	mu     sync.Mutex
	items  []*applyOperation
	logger *slog.Logger
}

var diagnosticLog = slog.New(slog.NewJSONHandler(os.Stderr, nil))

type operationKey struct{}

func operationContext(ctx context.Context, op *applyOperation) context.Context {
	if op == nil {
		return ctx
	}
	return context.WithValue(ctx, operationKey{}, op)
}
func operationFrom(ctx context.Context) *applyOperation {
	if ctx == nil {
		return nil
	}
	op, _ := ctx.Value(operationKey{}).(*applyOperation)
	return op
}
func (s *Server) beginOperation(h http.Header, kind string) *applyOperation {
	store := &s.traces
	store.mu.Lock()
	now := time.Now()
	op := &applyOperation{trace: operationTrace{ID: rand.Text(), Kind: safeEnum(kind, opKinds), Stage: "request", Status: "running", Providers: "not_checked", Fallback: "not_needed", Rollback: "not_needed", Method: "pending", Reason: "pending"}, started: now, entered: now, logger: store.logger}
	if op.logger == nil {
		op.logger = diagnosticLog
	}
	if len(store.items) == 16 {
		copy(store.items, store.items[1:])
		store.items[len(store.items)-1] = op
	} else {
		store.items = append(store.items, op)
	}
	store.mu.Unlock()
	h.Set("X-Miru-Operation", op.trace.ID)
	op.note("started", "request")
	return op
}
func (s *operationStore) lookup(id string) *applyOperation {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == "latest" && len(s.items) > 0 {
		return s.items[len(s.items)-1]
	}
	for _, op := range s.items {
		if op.trace.ID == id {
			return op
		}
	}
	return nil
}
func (op *applyOperation) snapshot() operationTrace {
	op.mu.Lock()
	defer op.mu.Unlock()
	v := op.trace
	v.Events = slices.Clone(v.Events)
	if v.FirstFailure != nil {
		f := *v.FirstFailure
		v.FirstFailure = &f
	}
	if v.Status == "running" {
		v.ElapsedMS = time.Since(op.started).Milliseconds()
	}
	return v
}

// op.mu must be held. For a stage exit 'duration_ms' is time spent in the
// stage named by the event, not time spent waiting for the whole operation.
func (op *applyOperation) recordLocked(event, value string, now time.Time) {
	t := &op.trace
	op.seq++
	t.ElapsedMS = now.Sub(op.started).Milliseconds()
	e := traceEvent{op.seq, event, t.Stage, value, t.ElapsedMS, now.Sub(op.entered).Milliseconds()}
	if len(t.Events) == 32 {
		copy(t.Events, t.Events[1:])
		t.Events[len(t.Events)-1] = e
	} else {
		t.Events = append(t.Events, e)
	}
	firstStage, firstCode := "", ""
	if t.FirstFailure != nil {
		firstStage = t.FirstFailure.Stage
		firstCode = t.FirstFailure.Code
	}
	op.logger.Info("miru.apply", "operation_id", t.ID, "kind", t.Kind, "revision", t.Revision, "method", t.Method, "reason", t.Reason, "event", event, "stage", t.Stage, "value", value, "status", t.Status, "elapsed_ms", e.ElapsedMS, "duration_ms", e.DurationMS, "providers", t.Providers, "fallback", t.Fallback, "rollback", t.Rollback, "recovery_providers", t.RecoveryProviders, "first_failed_stage", firstStage, "first_failure_code", firstCode)
}
func (op *applyOperation) note(event, value string) {
	op.mu.Lock()
	defer op.mu.Unlock()
	op.recordLocked(event, value, time.Now())
}
func (op *applyOperation) revisionBytes(data []byte) {
	if op == nil || data == nil {
		return
	}
	op.revisionDigest(sha256.Sum256(data))
}
func (op *applyOperation) revisionDigest(d [sha256.Size]byte) {
	if op == nil {
		return
	}
	r := strings.Trim(revisionToken(d), "\"")
	op.mu.Lock()
	defer op.mu.Unlock()
	if op.trace.Revision != r {
		op.trace.Revision = r
		op.recordLocked("revision", "identified", time.Now())
	}
}
func (op *applyOperation) selection(method, reason string) {
	if op == nil {
		return
	}
	op.mu.Lock()
	defer op.mu.Unlock()
	op.trace.Method = safeEnum(method, opMethods)
	op.trace.Reason = safeEnum(reason, opReasons)
	op.recordLocked("selected", "", time.Now())
}
func (op *applyOperation) step(stage string) {
	if op == nil {
		return
	}
	op.mu.Lock()
	defer op.mu.Unlock()
	stage = safeEnum(stage, opStages)
	if stage == op.trace.Stage || op.trace.Status != "running" {
		return
	}
	now := time.Now()
	op.recordLocked("stage_end", "", now)
	op.trace.Stage = stage
	op.entered = now
	op.recordLocked("stage_begin", "", now)
}
func (op *applyOperation) failure(code string) {
	if op == nil {
		return
	}
	op.mu.Lock()
	defer op.mu.Unlock()
	c := safeEnum(code, opErrors)
	if op.trace.FirstFailure == nil {
		op.trace.FirstFailure = &traceFailure{op.trace.Stage, c}
	}
	op.recordLocked("failure", c, time.Now())
}
func (op *applyOperation) state(kind, value, set string) {
	if op == nil {
		return
	}
	op.mu.Lock()
	defer op.mu.Unlock()
	v := safeEnum(value, set)
	switch kind {
	case "providers":
		if op.trace.Rollback == "attempted" {
			op.trace.RecoveryProviders = v
		} else {
			op.trace.Providers = v
		}
	case "fallback":
		op.trace.Fallback = v
	case "rollback":
		op.trace.Rollback = v
	}
	op.recordLocked(kind, v, time.Now())
}
func (op *applyOperation) provider(state string) { op.state("providers", state, providerStates) }
func (op *applyOperation) fallback(state string) { op.state("fallback", state, outcomeStates) }
func (op *applyOperation) rollback(state string) { op.state("rollback", state, outcomeStates) }
func (op *applyOperation) finish(code int) {
	if op == nil {
		return
	}
	op.mu.Lock()
	defer op.mu.Unlock()
	if op.trace.Status != "running" {
		return
	}
	now := time.Now()
	if op.trace.Method == "pending" {
		op.trace.Method = "not_selected"
		op.trace.Reason = "not_reached"
	}
	if code >= 400 {
		if op.trace.FirstFailure == nil {
			op.trace.FirstFailure = &traceFailure{op.trace.Stage, "operation_failed"}
		}
		op.trace.Status = "failed"
	} else {
		op.trace.Status = "succeeded"
	}
	op.recordLocked("stage_end", "", now)
	op.trace.Stage = "complete"
	op.entered = now
	op.recordLocked("finished", op.trace.Status, now)
}
func (s *Server) handleOperation(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" && r.Method != "HEAD" {
		writeError(w, 405, "GET or HEAD required")
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/operations/")
	if len(id) > 64 || id == "" || strings.Contains(id, "/") {
		writeError(w, 404, "Unknown operation")
		return
	}
	trace := s.traces.lookup(id)
	if trace == nil && id != "latest" {
		writeError(w, 404, "Unknown or expired operation")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method == "HEAD" {
		w.WriteHeader(200)
		return
	}
	var out *operationTrace
	if trace != nil {
		v := trace.snapshot()
		out = &v
	}
	writeJSON(w, 200, struct {
		Operation *operationTrace `json:"operation"`
	}{out})
}

func firstOperation(ops []*applyOperation) *applyOperation {
	if len(ops) > 0 {
		return ops[0]
	}
	return nil
}
func (op *applyOperation) selectIfPending(method, reason string) {
	if op == nil {
		return
	}
	op.mu.Lock()
	pending := op.trace.Method == "pending"
	op.mu.Unlock()
	if pending {
		op.selection(method, reason)
	}
}
func (op *applyOperation) failAt(stage, code string) { op.step(stage); op.failure(code) }
func (s *Server) traceProviderRefresh(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			next(w, r)
			return
		}
		rec := httptest.NewRecorder()
		op := s.beginOperation(rec.Header(), "provider_refresh")
		op.selection("provider_put", "provider_only")
		op.step("revision")
		next(rec, r.WithContext(operationContext(r.Context(), op)))
		op.finish(rec.Code)
		sendRecorded(w, rec)
	}
}

func (op *applyOperation) firstFailureIfMissing(code string) {
	if op == nil {
		return
	}
	op.mu.Lock()
	defer op.mu.Unlock()
	if op.trace.FirstFailure == nil {
		c := safeEnum(code, opErrors)
		op.trace.FirstFailure = &traceFailure{op.trace.Stage, c}
		op.recordLocked("failure", c, time.Now())
	}
}
