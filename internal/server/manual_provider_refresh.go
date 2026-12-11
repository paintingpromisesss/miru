package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"miru/internal/config"
	"miru/internal/urlpolicy"
)

const maxManualRefreshes = 4
const manualRefreshTimeout = 15 * time.Second

type manualUpdates struct {
	// Independent providers can update in parallel, but an apply/reload must not
	// change the endpoint, source or name while the request is in flight.
	runtime sync.RWMutex
	mu      sync.Mutex
	pending map[providerID]bool
}

func (u *manualUpdates) start(id providerID) int {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.pending[id] {
		return http.StatusConflict
	}
	if len(u.pending) >= maxManualRefreshes {
		return http.StatusTooManyRequests
	}
	if u.pending == nil {
		u.pending = map[providerID]bool{}
	}
	u.pending[id] = true
	return 0
}
func (u *manualUpdates) finish(id providerID) {
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.pending, id)
}

func manualHTTPSource(kind, raw string) bool {
	if kind != "http" {
		return false
	}
	_, err := urlpolicy.ParsePublic(raw)
	return err == nil
}

type refreshSelector struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}
type manualProviderStatus struct {
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	Count     int       `json:"count"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (sel refreshSelector) eligible(snap *configSnapshot) (found, allowed bool) {
	if sel.Kind == "rules" {
		for _, p := range snap.providers {
			if p.Name == sel.Name {
				return true, manualHTTPSource(p.Type, p.URL)
			}
		}
	} else {
		for _, p := range snap.proxyProviders {
			if p.Name == sel.Name {
				return true, p.Refreshable
			}
		}
	}
	return false, false
}

func (s *Server) handleProviderRefresh(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeError(w, http.StatusMethodNotAllowed, "Use POST to refresh a configured provider")
		return
	}
	op := operationFrom(r.Context())
	var sel refreshSelector
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&sel); err != nil || sel.Kind != "rules" && sel.Kind != "proxies" || sel.Name == "." || sel.Name == ".." || config.ValidateProviderName(sel.Name) != nil {
		op.failure("request_rejected")
		writeError(w, 400, "Select one provider by kind and exact name")
		return
	}
	if !s.manual.runtime.TryRLock() {
		op.failure("request_rejected")
		writeError(w, 409, "A configuration apply is in progress; try again after it completes")
		return
	}
	defer s.manual.runtime.RUnlock()
	snap, err := s.readSnapshot()
	if err != nil {
		op.failure("source_unavailable")
		writeError(w, 500, "Could not read the provider configuration")
		return
	}
	op.revisionDigest(snap.sourceDigest)
	if values := r.Header.Values("If-Match"); len(values) > 0 && (len(values) != 1 || values[0] != revisionToken(snap.sourceDigest)) {
		op.failure("revision_conflict")
		revisionConflict(w)
		return
	}
	if found, eligible := sel.eligible(snap); !found {
		op.failure("request_rejected")
		writeError(w, 404, "Configured provider not found")
		return
	} else if !eligible {
		op.failure("request_rejected")
		writeError(w, 400, "Only configured HTTP providers with an approved source can be refreshed")
		return
	}
	id := providerID{sel.Kind, sel.Name}
	switch s.manual.start(id) {
	case http.StatusConflict:
		op.failure("request_rejected")
		writeError(w, 409, "This provider already has an update in progress")
		return
	case http.StatusTooManyRequests:
		w.Header().Set("Retry-After", "1")
		op.failure("request_rejected")
		writeError(w, 429, "Too many provider updates in progress")
		return
	}
	defer s.manual.finish(id)
	if r.Context().Err() != nil {
		op.failure("request_rejected")
		writeError(w, http.StatusRequestTimeout, "Update canceled before dispatch")
		return
	}
	// After dispatch a core update is not undone by a detached browser.
	// Keep deduplication through its bounded controller acknowledgement.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), manualRefreshTimeout)
	defer cancel()
	op.step("controller")
	conn := s.connectionFor(snap)
	if conn.origin == "" {
		op.failure("controller_unavailable")
		writeError(w, 503, "No controller available for this configuration")
		return
	}
	path := "/providers/" + sel.Kind + "/" + url.PathEscape(sel.Name)
	response, err := s.manualControllerRequest(ctx, conn, http.MethodPut, path)
	if err != nil {
		manualControllerError(w, ctx, err, false)
		return
	}
	code := response.StatusCode
	response.Body.Close()
	if code != http.StatusNoContent {
		op.failure("controller_unavailable")
		writeError(w, 502, "Controller did not confirm the provider update")
		return
	}
	// Mihomo v1.19.32 has a single-proxy-provider GET, but no single-rule-provider GET.
	op.step("providers")
	op.provider("checking")
	readPath := path
	if sel.Kind == "rules" {
		readPath = "/providers/rules"
	}
	response, err = s.manualControllerRequest(ctx, conn, http.MethodGet, readPath)
	if err != nil {
		manualControllerError(w, ctx, err, true)
		return
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		manualControllerError(w, ctx, nil, true)
		return
	}
	const limit = 4 << 20
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || len(body) > limit {
		manualControllerError(w, ctx, err, true)
		return
	}
	if sel.Kind == "rules" {
		var collection struct{ Providers map[string]json.RawMessage }
		if err := json.Unmarshal(body, &collection); err != nil {
			manualControllerError(w, ctx, err, true)
			return
		}
		body = collection.Providers[sel.Name]
	}
	status, ok := sel.status(body, snap)
	if !ok {
		manualControllerError(w, ctx, nil, true)
		return
	}
	latest, err := s.readSnapshot()
	if err != nil || latest != snap {
		op.provider("unconfirmed")
		op.failAt("revision", "source_changed")
		writeError(w, 409, "Controller accepted the update, but configuration changed; reload to review current provider status")
		return
	}
	op.provider("ready")
	writeJSON(w, 200, status)
}
func (s *Server) manualControllerRequest(ctx context.Context, c controllerConnection, method, path string) (*http.Response, error) {
	r, err := c.request(ctx, method, path, nil)
	if err != nil {
		return nil, err
	}
	return s.controllerDo(r)
}
func manualControllerError(w http.ResponseWriter, ctx context.Context, err error, accepted bool) {
	op := operationFrom(ctx)
	if accepted {
		op.provider("unconfirmed")
		op.failure("provider_unready")
	} else {
		op.failure("controller_unavailable")
	}
	msg := "Controller did not confirm the provider update"
	code := http.StatusBadGateway
	if accepted {
		msg = "Controller accepted the update, but selected provider status could not be verified"
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		code = http.StatusGatewayTimeout
		msg += " (timed out)"
	}
	writeError(w, code, msg)
}
func (sel refreshSelector) status(data []byte, snap *configSnapshot) (manualProviderStatus, bool) {
	// Do not return error bodies, extra providers, provider URLs or node names.
	var p struct {
		Name, Type, VehicleType, Behavior, Format string
		UpdatedAt                                 time.Time
		RuleCount                                 *int
		Proxies                                   []struct{ Name string }
	}
	if json.Unmarshal(data, &p) != nil || p.Name != sel.Name || !strings.EqualFold(p.VehicleType, "http") || p.UpdatedAt.IsZero() {
		return manualProviderStatus{}, false
	}
	count := 0
	if sel.Kind == "rules" {
		if !strings.EqualFold(p.Type, "Rule") || p.RuleCount == nil {
			return manualProviderStatus{}, false
		}
		for _, cfg := range snap.providers {
			if cfg.Name != sel.Name {
				continue
			}
			if !strings.EqualFold(cfg.Behavior, p.Behavior) || !strings.EqualFold(cfg.Format, p.Format) {
				return manualProviderStatus{}, false
			}
			break
		}
		count = *p.RuleCount
	} else {
		if !strings.EqualFold(p.Type, "Proxy") {
			return manualProviderStatus{}, false
		}
		for _, node := range p.Proxies {
			if node.Name == "" {
				return manualProviderStatus{}, false
			}
		}
		count = len(p.Proxies)
	}
	return manualProviderStatus{sel.Kind, sel.Name, count, p.UpdatedAt.UTC()}, count > 0
}
