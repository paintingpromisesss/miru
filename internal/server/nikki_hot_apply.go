package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"reflect"
	"strconv"
	"strings"
	"time"

	"miru/internal/config"
)

type nikkiApplyPlan struct {
	candidate                nikkiCandidate
	method, reason           string
	runtimeTouched, fallback bool
	observe                  func(context.Context) (nikkiRuntimeStamp, error) // production witness, replaceable by local tests
}
type nikkiRuntimeStamp struct {
	pid      int
	started  string
	firewall [sha256.Size]byte
}

func classifyNikkiApply(previous, next []byte) (string, string, error) {
	a, err := parseNikkiProfile(previous)
	if err != nil {
		return "", "", err
	}
	b, err := parseNikkiProfile(next)
	if err != nil {
		return "", "", err
	}
	if reflect.DeepEqual(a, b) {
		return "unchanged", "unchanged", nil
	}
	allowed := map[string]bool{"rules": true, "proxy-groups": true, "rule-providers": true, "proxy-providers": true}
	for key, val := range a {
		nextVal, ok := b[key]
		if !allowed[key] && (!ok || !reflect.DeepEqual(val, nextVal)) {
			return "nikki_restart", "outside_allowlist", nil
		}
	}
	for key := range b {
		if _, ok := a[key]; !ok && !allowed[key] {
			return "nikki_restart", "outside_allowlist", nil
		}
	}
	return "nikki_hot_reload", "routing_only", nil
}

func (s *Server) prepareNikkiApply(ctx context.Context, before, after []byte) (*nikkiApplyPlan, error) {
	if s.mode != "nikki" || s.apply != nil || s.restartService != nil {
		return nil, nil
	}
	candidate, err := s.nikkiRuntimeCandidate(ctx, before, after)
	if err != nil {
		return nil, err
	}
	method, reason, err := classifyNikkiApply(candidate.previous, candidate.next)
	if err != nil {
		return nil, err
	}
	return &nikkiApplyPlan{candidate: candidate, method: method, reason: reason, observe: observeNikkiRuntime}, nil
}

func localReloadController(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	if strings.EqualFold(u.Hostname(), "localhost") {
		return true
	}
	addr, err := netip.ParseAddr(u.Hostname())
	return err == nil && addr.Unmap().IsLoopback()
}

func observeNikkiRuntime(ctx context.Context) (nikkiRuntimeStamp, error) {
	pidText, err := os.ReadFile("/var/run/nikki/nikki.pid")
	if err != nil {
		return nikkiRuntimeStamp{}, errors.New("Nikki PID unavailable")
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(pidText)))
	if err != nil || pid <= 1 {
		return nikkiRuntimeStamp{}, errors.New("Nikki PID is invalid")
	}
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return nikkiRuntimeStamp{}, errors.New("Nikki core process unavailable")
	}
	tail := strings.LastIndex(string(stat), ") ")
	var cols []string
	if tail >= 0 {
		cols = strings.Fields(string(stat[tail+2:]))
	}
	// Field 22, starttime, after PID and the parenthesized comm.
	if len(cols) <= 19 {
		return nikkiRuntimeStamp{}, errors.New("Cannot identify the Nikki process generation")
	}
	ex, err := readNftExpectation(ctx)
	if err != nil {
		return nikkiRuntimeStamp{}, err
	}
	stamp := nikkiRuntimeStamp{pid: pid, started: cols[19]}
	if !ex.enabled {
		return stamp, nil
	}
	raw, err := commandRead(ctx, 2<<20, "nft", "--terse", "--json", "list", "table", "inet", "nikki")
	if err != nil || !ex.matches(raw) {
		return nikkiRuntimeStamp{}, errors.New("Cannot verify current Nikki firewall")
	}
	stamp.firewall, err = stableNftDigest(raw)
	return stamp, err
}

func stableNftDigest(raw []byte) ([sha256.Size]byte, error) {
	var data any
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	if err := dec.Decode(&data); err != nil {
		return [sha256.Size]byte{}, errors.New("Invalid Nikki firewall state")
	}
	var clean func(any)
	clean = func(v any) {
		switch item := v.(type) {
		case map[string]any:
			if ctr, ok := item["counter"].(map[string]any); ok {
				delete(ctr, "packets")
				delete(ctr, "bytes")
			}
			for _, value := range item {
				clean(value)
			}
		case []any:
			for _, value := range item {
				clean(value)
			}
		}
	}
	clean(data)
	canonical, err := json.Marshal(data)
	if err != nil {
		return [sha256.Size]byte{}, errors.New("Cannot inspect Nikki firewall state")
	}
	return sha256.Sum256(canonical), nil
}

func (s *Server) requestNikkiHot(ctx context.Context, conn controllerConnection) error {
	body, err := json.Marshal(map[string]string{"path": s.effectivePath})
	if err != nil {
		return errors.New("Cannot prepare the Nikki reload request")
	}
	req, err := conn.request(ctx, http.MethodPut, "/configs?force=false", strings.NewReader(string(body)))
	if err != nil {
		return errors.New("Cannot prepare the Nikki reload request")
	}
	req.Header.Set("Content-Type", "application/json")
	r, err := s.controllerDo(req)
	if err != nil {
		return errors.New("Nikki controller hot reload failed")
	}
	defer r.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 4096))
	if r.StatusCode != http.StatusOK && r.StatusCode != http.StatusNoContent {
		return errors.New("Nikki controller rejected hot reload")
	}
	return nil
}

func (s *Server) executePreparedApply(plan *nikkiApplyPlan, checks []providerCheck, before, after []byte, ops ...*applyOperation) error {
	op := firstOperation(ops)
	if plan == nil {
		return s.applyAndConfirmRevision(checks, before, after, op)
	}
	op.selection(plan.method, plan.reason)
	if plan.method == "unchanged" {
		op.provider("not_needed")
		return nil
	}
	ctx, cancel := context.WithTimeout(operationContext(context.Background(), op), applyTimeout)
	defer cancel()
	effectiveBefore, err := readProviderConfig(plan.candidate.previous, "standalone")
	if err != nil {
		return err
	}
	effectiveAfter, err := readProviderConfig(plan.candidate.next, "standalone")
	if err != nil {
		return err
	}
	effectiveChecks := providerChecks(effectiveBefore, effectiveAfter)
	restart := func() error {
		if err := verifyCurrentFile(s.configPath, after); err != nil {
			return err
		}
		plan.runtimeTouched = true
		if err := s.applyRevision(ctx, effectiveChecks, before, after); err != nil {
			return err
		}
		runtime, err := readNikkiProfile(s.effectivePath)
		if err != nil || !equalNikkiProfiles(runtime, plan.candidate.next) {
			op.failAt("generated_profile", "generated_mismatch")
			return errors.New("Nikki restart did not reproduce the validated runtime profile")
		}
		return nil
	}
	if plan.method == "nikki_restart" {
		return restart()
	}
	oldView, err := parseRoutingView(plan.candidate.previous, "standalone")
	if err != nil {
		return err
	}
	newView, err := parseRoutingView(plan.candidate.next, "standalone")
	if err != nil {
		return err
	}

	conn := s.connectionFromView(oldView)
	if !localReloadController(conn.origin) {
		plan.method, plan.reason = "nikki_restart", "controller_not_local"
		op.selection(plan.method, plan.reason)
		return restart()
	}
	observeCtx, stop := context.WithTimeout(ctx, 2*time.Second)
	previousStamp, err := plan.observe(observeCtx)
	stop()
	if err != nil {
		plan.method, plan.reason = "nikki_restart", "runtime_evidence_unavailable"
		op.selection(plan.method, plan.reason)
		return restart()
	}
	hotCtx, endHot := context.WithTimeout(context.WithValue(ctx, connectionCtxKey{}, conn), 8*time.Second)
	err = s.runNikkiHot(hotCtx, plan, conn, oldView, newView, effectiveChecks, previousStamp)
	endHot()
	if err == nil {
		return nil
	}
	if !plan.runtimeTouched || errors.Is(err, errSourceChanged) {
		return err
	}
	// Never restart over a separately replaced run profile.
	if err := verifyCurrentFile(s.effectivePath, plan.candidate.next); err != nil {
		return err
	}
	plan.fallback = true
	op.failure("hot_reload_failed")
	op.fallback("attempted")
	op.step("fallback")
	err = restart()
	if err != nil {
		op.fallback("failed")
	} else {
		op.fallback("succeeded")
	}
	return err
}

func (s *Server) runNikkiHot(ctx context.Context, plan *nikkiApplyPlan, conn controllerConnection, oldView, newView routingView, checks []providerCheck, beforeStamp nikkiRuntimeStamp) error {
	op := operationFrom(ctx)
	op.step("generated_profile")
	if err := config.AtomicBytesIf(s.effectivePath, plan.candidate.next, func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return verifyCurrentFile(s.effectivePath, plan.candidate.previous)
	}); err != nil {
		op.failure("publication_failed")
		return err
	}
	plan.runtimeTouched = true
	op.step("controller")
	started := time.Now()
	if err := s.requestNikkiHot(ctx, conn); err != nil {
		op.failure("hot_reload_failed")
		return err
	}
	op.step("active_routing")
	for !s.activeMatches(ctx, oldView, newView, newView, false) {
		if !probeAgain(ctx, 150*time.Millisecond) {
			op.failure("active_mismatch")
			return errors.New("Hot reload did not confirm active routing")
		}
	}
	if len(checks) > 0 {
		op.step("providers")
		op.provider("checking")
		if err := s.waitForProviders(ctx, checks, started); err != nil {
			op.provider("unconfirmed")
			op.failure("provider_unready")
			return err
		}
		op.provider("ready")
	} else {
		op.provider("not_needed")
	}
	if err := verifyCurrentFile(s.effectivePath, plan.candidate.next); err != nil {
		return err
	}
	op.step("firewall")
	afterStamp, err := plan.observe(ctx)
	if err != nil || beforeStamp != afterStamp {
		op.failure("firewall_unconfirmed")
		return errors.New("Hot reload did not preserve process and firewall identity")
	}
	return nil
}

func (s *Server) recoverPreparedApply(plan *nikkiApplyPlan, checks []providerCheck, rejected, previous []byte, ops ...*applyOperation) error {
	op := firstOperation(ops)
	if plan == nil {
		return s.applyAndConfirmRevision(checks, rejected, previous, op)
	}
	if !plan.runtimeTouched {
		return nil
	}
	current, err := readNikkiProfile(s.effectivePath)
	if err != nil {
		return errors.New("Cannot read the runtime profile for recovery")
	}
	if !equalNikkiProfiles(current, plan.candidate.previous) {
		if !equalNikkiProfiles(current, plan.candidate.next) {
			return errors.New("A separate Nikki runtime revision was left unchanged")
		}
		if err := config.AtomicBytesIf(s.effectivePath, plan.candidate.previous, func() error { return verifyCurrentFile(s.effectivePath, current) }); err != nil {
			return errors.New("Cannot restore the previous Nikki profile")
		}
	}
	effectiveBefore, err := readProviderConfig(plan.candidate.next, "standalone")
	if err != nil {
		return err
	}
	effectiveAfter, err := readProviderConfig(plan.candidate.previous, "standalone")
	if err != nil {
		return err
	}
	if err := s.applyAndConfirmRevision(providerChecks(effectiveBefore, effectiveAfter), rejected, previous, op); err != nil {
		return err
	}
	runtime, err := readNikkiProfile(s.effectivePath)
	if err != nil || !equalNikkiProfiles(runtime, plan.candidate.previous) {
		return errors.New("Could not verify the restored Nikki runtime profile")
	}
	return nil
}

func setNikkiApplyMethod(h http.Header, plan *nikkiApplyPlan) {
	if plan == nil {
		return
	}
	h.Set("X-Miru-Apply-Method", plan.method)
	h.Set("X-Miru-Apply-Reason", plan.reason)
	h.Set("X-Miru-Apply-Fallback", strconv.FormatBool(plan.fallback))
}
