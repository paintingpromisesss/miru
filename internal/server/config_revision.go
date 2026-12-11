package server

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"os"
)

// An API token should not expose an unkeyed digest of a file that contains
// credentials. Restart invalidates tokens; clients refresh after a conflict.
var revisionKey = []byte(rand.Text())
var errSourceChanged = errors.New("configuration changed on disk")

const expectedRuleHeader = "X-Miru-Expected-Rule"

func revisionToken(digest [sha256.Size]byte) string {
	h := hmac.New(sha256.New, revisionKey)
	_, _ = h.Write(digest[:])
	return `"` + hex.EncodeToString(h.Sum(nil)) + `"`
}

func revisionConflict(w http.ResponseWriter) {
	w.Header().Set("X-Miru-Conflict", "revision")
	writeError(w, http.StatusConflict, "Configuration changed. Refresh and repeat the edit.")
}

func requireRevision(w http.ResponseWriter, r *http.Request, before []byte) bool {
	values := r.Header.Values("If-Match")
	if len(values) == 0 {
		writeError(w, http.StatusPreconditionRequired, "Read the current configuration revision before editing.")
		return false
	}
	expected := revisionToken(sha256.Sum256(before))
	if len(values) != 1 || !hmac.Equal([]byte(values[0]), []byte(expected)) {
		revisionConflict(w)
		return false
	}
	return true
}

func (s *Server) requireRulePosition(w http.ResponseWriter, r *http.Request, index int, allowEnd bool) bool {
	rules, valid := s.editor.RulesForPositions()
	if !valid {
		writeError(w, http.StatusBadRequest, "Rules contain invalid YAML entries; positional editing is disabled.")
		return false
	}
	if index < 0 || index > len(rules) || index == len(rules) && !allowEnd {
		writeError(w, http.StatusBadRequest, "Rule index out of bounds.")
		return false
	}
	values := r.Header.Values(expectedRuleHeader)
	if len(values) == 0 {
		writeError(w, http.StatusPreconditionRequired, "An expected rule is required for a positional edit.")
		return false
	}
	actual := ""
	if index < len(rules) {
		actual = rules[index]
	}
	expected, err := url.PathUnescape(values[0])
	if len(values) != 1 || err != nil || expected != actual {
		revisionConflict(w)
		return false
	}
	return true
}

func verifyCurrentFile(path string, expected []byte) error {
	actual, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(actual, expected) {
		return errSourceChanged
	}
	return nil
}
