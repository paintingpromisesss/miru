package server

import (
	"encoding/json"
	"testing"
	"time"
)

func TestReadinessRecognizesMihomoWireFormats(t *testing.T) {
	// Mihomo v1.19.32 /providers/rules uses the names of its rule-format
	// types, not config.yaml's tokens. Still reject a different format.
	for _, tc := range []struct {
		configured, report string
		ok                 bool
	}{
		{"text", "TextRule", true}, {"yaml", "YamlRule", true}, {"mrs", "MrsRule", true},
		{"", "YamlRule", true}, {"text", "text", true},
		{"text", "YamlRule", false}, {"mrs", "unknown", false}, {"text", "TextRuleExtra", false},
	} {
		t.Run(tc.configured+"_"+tc.report, func(t *testing.T) {
			check := providerCheck{id: providerID{"rules", "fixture"}, def: map[string]any{"behavior": "domain", "type": "file", "format": tc.configured}}
			providers := map[string]json.RawMessage{"fixture": json.RawMessage(`{"name":"fixture","type":"Rule","vehicleType":"File","behavior":"Domain","format":"` + tc.report + `","ruleCount":1,"updatedAt":"2026-01-19T13:00:00Z"}`)}
			if got := check.confirmed(providers, time.Now()); got != tc.ok {
				t.Fatalf("config %q, controller %q: confirmed=%v", tc.configured, tc.report, got)
			}
		})
	}
}

func TestChangedFileProviderCanProveOlderMtime(t *testing.T) {
	started := time.Now()
	mtime := started.Add(-time.Hour)
	check := providerCheck{id: providerID{"rules", "file-list"}, def: map[string]any{"type": "file", "behavior": "classical", "format": "text"}, previous: map[string]any{"type": "file", "behavior": "classical", "format": "text"}, changed: true}
	raw, err := json.Marshal(map[string]any{"name": "file-list", "type": "Rule", "vehicleType": "File", "behavior": "Classical", "format": "TextRule", "ruleCount": 5, "updatedAt": mtime})
	if err != nil {
		t.Fatal(err)
	}
	observed := map[string]json.RawMessage{"file-list": raw}
	if check.confirmed(observed, started) {
		t.Fatal("old data alone confirmed a new file")
	}
	check.fileMtime = mtime
	if !check.confirmed(observed, started) {
		t.Fatal("the core's rule file matched the new rooted file's distinct timestamp")
	}
	check.fileMtime = mtime.Add(time.Minute)
	if check.confirmed(observed, started) {
		t.Fatal("a different file timestamp unexpectedly matched")
	}
}
