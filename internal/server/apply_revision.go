package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"
)

// A stable private view of the generated file while a writer owns the
// transaction. Never publish staged bytes to concurrent read handlers.
type observedRun struct {
	info os.FileInfo
	view routingView
}

func (r *observedRun) load(path string) error {
	info, e := os.Stat(path)
	if e != nil || !info.Mode().IsRegular() {
		return errors.New("unavailable Nikki run profile")
	}
	if r.info != nil && sameGeneration(r.info, info) {
		return nil
	}
	b, e := os.ReadFile(path)
	if e != nil {
		return errors.New("unreadable Nikki run profile")
	}
	again, e := os.Stat(path)
	if e != nil || !sameGeneration(info, again) {
		return errors.New("Nikki run profile is changing")
	}
	view, e := parseRoutingView(b, "standalone")
	if e != nil {
		return e
	}
	r.view, r.info = view, info
	return nil
}
func (s *Server) connectionFromView(v routingView) controllerConnection {
	c := controllerConnection{s.mihomoAPI, s.mihomoSecret}
	if c.origin == "" && s.mode == "nikki" {
		c.origin = localControllerOrigin(v.listen)
	}
	if c.secret == "" {
		c.secret = v.secret
	}
	return c
}

// An active controller may briefly expose old routing/provider state after
// acknowledging a reload. Each operation has one deadline independent of the
// request once the source has been written; recovery receives its own budget.
func (s *Server) applyAndConfirmRevision(checks []providerCheck, beforeData, afterData []byte, ops ...*applyOperation) error {
	ctx, cancel := context.WithTimeout(operationContext(context.Background(), firstOperation(ops)), applyTimeout)
	defer cancel()
	return s.applyRevision(ctx, checks, beforeData, afterData)
}
func (s *Server) applyRevision(ctx context.Context, checks []providerCheck, beforeData, afterData []byte) error {
	op := operationFrom(ctx)
	if s.mode == "nikki" {
		op.selectIfPending("nikki_restart", "manual_request")
	} else {
		op.selectIfPending("standalone_reload", "standalone")
	}
	op.step("controller")

	if s.apply != nil {
		if e := s.apply(); e != nil {
			op.failure("controller_unavailable")
			return errors.New("apply failed")
		}
		return nil
	}
	op.step("validate")
	before, e := parseRoutingView(beforeData, s.mode)
	if e != nil {
		op.failure("invalid_profile")
		return e
	}
	after, e := parseRoutingView(afterData, s.mode)
	if e != nil {
		op.failure("invalid_profile")
		return e
	}
	manual := beforeData == nil
	started := time.Now()
	c := s.connectionFromView(after)
	if s.mode == "nikki" {
		op.step("preflight")
		ex, e := readNftExpectation(ctx)
		if e != nil {
			op.failure("uci_conflict")
			return e
		}
		var prior *routingView
		var run observedRun
		if run.load(s.effectivePath) == nil {
			v := run.view
			prior = &v
		}
		op.step("controller")
		if s.restartService != nil {
			e = s.restartService(ctx)
		} else {
			e = exec.CommandContext(ctx, "/etc/init.d/nikki", "restart").Run()
		}
		if e != nil {
			op.failure("restart_failed")
			return errors.New("Nikki restart failed")
		}
		op.step("generated_profile")
		seen := map[string]bool{}
		firstSeen := func(stage string) {
			if !seen[stage] {
				seen[stage] = true
				op.step(stage)
			}
		}
		var last string
		readyCtx, stop := context.WithTimeout(ctx, 60*time.Second)
		defer stop()
		for {
			last = "generated routing"
			if run.load(s.effectivePath) == nil && generatedMatches(before, after, run.view, prior) {
				c = s.connectionFromView(run.view)
				probe := context.WithValue(readyCtx, connectionCtxKey{}, c)
				last = "controller"
				firstSeen("controller")
				if s.checkMihomo(probe, c).Alive {
					last = "active routing"
					firstSeen("active_routing")
					if s.activeMatches(probe, before, after, run.view, manual) {
						last = "nftables"
						firstSeen("firewall")
						if ex.ready(probe) {
							break
						}
					}
				}
			}
			if !probeAgain(readyCtx, 300*time.Millisecond) {
				switch last {
				case "generated routing":
					op.failAt("generated_profile", "generated_mismatch")
				case "controller":
					op.failAt("controller", "controller_unavailable")
				case "active routing":
					op.failAt("active_routing", "active_mismatch")
				case "nftables":
					op.failAt("firewall", "firewall_unconfirmed")
				}
				return fmt.Errorf("Nikki apply unconfirmed: %s", last)
			}
		}
	} else {
		initial := c
		if !manual {
			initial = s.connectionFromView(before)
		}
		op.step("controller")
		if e := s.reloadStandalone(context.WithValue(ctx, connectionCtxKey{}, initial)); e != nil {
			op.failure("controller_unavailable")
			return e
		}
		probes, stop := context.WithTimeout(context.WithValue(ctx, connectionCtxKey{}, c), providerConfirmationTimeout)
		defer stop()
		op.step("active_routing")
		for !s.activeMatches(probes, before, after, after, manual) {
			if !probeAgain(probes, 150*time.Millisecond) {
				op.failure("active_mismatch")
				return errors.New("core apply unconfirmed: active routing does not match the saved profile")
			}
		}
	}
	if len(checks) > 0 {
		op.step("providers")
		op.provider("checking")
		checkCtx, stop := context.WithTimeout(context.WithValue(ctx, connectionCtxKey{}, c), providerConfirmationTimeout)
		defer stop()
		if e := s.waitForProviders(checkCtx, checks, started); e != nil {
			op.provider("unconfirmed")
			op.failure("provider_unready")
			return &applyStageError{"providers", e}
		}
		op.provider("ready")
	} else {
		op.provider("not_needed")
	}
	return nil
}
func probeAgain(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
