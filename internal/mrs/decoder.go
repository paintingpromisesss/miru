package mrs

import (
	"bytes"
	"context"
	"errors"
	"strings"

	"gopkg.in/yaml.v3"
)

const maxPreviewRules = 200000
const maxPreviewMemory = 24 << 20

var (
	MagicBytes         = [4]byte{'M', 'R', 'S', 1} // MRSv1
	ErrInvalidMagic    = errors.New("invalid MRS magic bytes")
	ErrInvalidBehavior = errors.New("unsupported or invalid behavior")
	ErrInvalidVersion  = errors.New("invalid ruleset version")
)

type RuleType string

const (
	TypeDomain    RuleType = "domain"
	TypeIPCIDR    RuleType = "ipcidr"
	TypeClassical RuleType = "classical"
)

type DecodedRuleSet struct {
	Type  RuleType `json:"type"`
	Count int      `json:"count"`
	Rules []string `json:"rules"`
}

// DecodeAny uses YAML or text only when no binary signature is recognized.
func DecodeAny(data []byte) (*DecodedRuleSet, error) {
	if len(data) >= 4 && data[0] == 0x28 && data[1] == 0xb5 && data[2] == 0x2f && data[3] == 0xfd {
		return Decode(data)
	}
	if len(data) >= 4 && bytes.HasPrefix(data, MagicBytes[:3]) && data[3] < ' ' && !strings.ContainsRune("\t\r\n", rune(data[3])) {
		return DecodeMRS(data)
	}

	if len(data) > maxPreviewMemory || bytes.IndexByte(data, 0) >= 0 {
		return nil, errors.New("invalid or oversized text ruleset")
	}
	type yamlFile struct {
		Payload []string `yaml:"payload"`
	}
	var yf yamlFile
	if err := yaml.Unmarshal(data, &yf); err == nil && len(yf.Payload) > 0 {
		if len(yf.Payload) > maxPreviewRules {
			return nil, errors.New("too many rules for preview")
		}
		return &DecodedRuleSet{
			Type:  TypeClassical,
			Count: len(yf.Payload),
			Rules: yf.Payload,
		}, nil
	}

	var lines []string
	rawLines := bytes.Split(data, []byte("\n"))
	for _, l := range rawLines {
		trimmed := string(bytes.TrimSpace(l))
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") {
			continue
		}
		if len(lines) >= maxPreviewRules {
			return nil, errors.New("too many rules for preview")
		}
		lines = append(lines, trimmed)
	}

	return &DecodedRuleSet{
		Type:  TypeClassical,
		Count: len(lines),
		Rules: lines,
	}, nil
}

// DecodeMRS accepts raw or compressed MRS without trying text formats.
func DecodeMRS(data []byte) (*DecodedRuleSet, error) {
	return collectMRS(data, true)
}

// Decode reads zstd-compressed MRS.
func Decode(data []byte) (*DecodedRuleSet, error) {
	return collectMRS(data, false)
}

// VisitMRS visits the effective rules of raw or compressed MRS. It returns the
// rule type and actual emitted count on success, not the source header count.
// Domains use stable encoded trie order (DecodeMRS instead sorts its output).
// IP prefixes use source range order. A nil callback validates and counts.
// Callback strings may be retained. On error callers must discard partial
// results; context cancellation and errors returned by the visitor stop work.
func VisitMRS(ctx context.Context, data []byte, visit func(string) error) (RuleType, int, error) {
	sink := ruleSink{ctx: ctx, visit: visit}
	kind, _, err := walkMRS(ctx, data, true, &sink)
	if err != nil {
		return "", 0, err
	}
	return kind, sink.count, nil
}
