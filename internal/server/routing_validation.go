package server

import (
	"errors"
	"net/http"
	"strings"

	"miru/internal/config"
)

type routingErrorResponse struct {
	Error     string                `json:"error"`
	Locations []string              `json:"locations,omitempty"`
	Issues    []config.RoutingIssue `json:"issues,omitempty"`
}

// validateRoutingMutation checks the pending source change. It reads the
// effective runtime only when the edit needs inherited data: a new reference
// that the source cannot resolve, or a removed definition inherited rows could
// still use.
func (s *Server) validateRoutingMutation(before, after []byte) error {
	if s.editor == nil {
		return nil
	}
	beforeView, err := config.ParseRoutingView(before, s.mode, "source before save")
	if err != nil {
		return err
	}
	candidateView, err := config.ParseRoutingView(after, s.mode, "source")
	if err != nil {
		return err
	}
	return s.validateRoutingViews(beforeView, candidateView)
}

func (s *Server) validateRoutingViews(before, candidate *config.RoutingView) error {
	issues := config.RoutingChangeIssues(before, candidate)
	removed := config.RoutingIdentitiesRemoved(before, candidate)
	blocking := routingBlockers(issues, removed)
	unresolved := hasNewUnresolved(issues)
	if s.mode != "nikki" {
		if len(blocking) > 0 {
			return &config.RoutingError{Issues: blocking}
		}
		return nil
	}
	if !removed && !unresolved {
		if len(blocking) > 0 {
			return &config.RoutingError{Issues: blocking}
		}
		return nil
	}

	// A removed definition can be referenced by inherited rows, and a new
	// unresolved target may exist only in the runtime. Both require the
	// effective view; without it, fail closed rather than assume there are no
	// inherited references. Edits with neither change returned above without
	// reading the runtime.
	runtime, err := LoadEffectiveRouting(s.effectivePath)
	if err != nil {
		if len(blocking) > 0 {
			return &config.RoutingError{Issues: blocking}
		}
		return err
	}
	return ValidateNikkiRoutingChange(before, candidate, runtime)
}

func hasNewUnresolved(issues []config.RoutingIssue) bool {
	for _, issue := range issues {
		if issue.Code == "unresolved-reference" {
			return true
		}
	}
	return false
}

// routingBlockers keeps the problems that must block an edit. New unresolved
// targets are left to the existing handlers unless an identity was removed:
// a provider can supply outbound targets that the source view cannot know.
// ponytail: source-only target inventory is incomplete; tighten this once
// provider-supplied identities are available without a runtime check.
func routingBlockers(issues []config.RoutingIssue, removed bool) []config.RoutingIssue {
	var blocking []config.RoutingIssue
	for _, issue := range issues {
		switch issue.Code {
		case "duplicate-route":
			// Sibling rows are handled by the route editors and QUIC reconciler.
			continue
		case "unresolved-reference":
			if !removed {
				continue
			}
		}
		blocking = append(blocking, issue)
	}
	return blocking
}

func writeRoutingValidationError(w http.ResponseWriter, err error) {
	status := http.StatusConflict
	response := routingErrorResponse{Error: err.Error()}
	var routingErr *config.RoutingError
	if errors.As(err, &routingErr) {
		status = http.StatusBadRequest
		response.Issues = routingErr.Issues
		seen := map[string]bool{}
		for _, issue := range routingErr.Issues {
			for _, location := range issue.Locations {
				if location == "" || seen[location] {
					continue
				}
				seen[location] = true
				response.Locations = append(response.Locations, location)
			}
		}
		if len(response.Locations) > 0 && !strings.Contains(response.Error, response.Locations[0]) {
			response.Error += " (" + strings.Join(response.Locations, ", ") + ")"
		}
	}
	writeJSON(w, status, response)
}
