package config

import (
	"bytes"
	"errors"
	"fmt"
	"gopkg.in/yaml.v3"
	"io"
	"os"
	"strconv"
	"strings"
)

// LoadStartupProfile requires one non-empty mapping. In particular do not let an
// empty or multi-document file silently become a different editable document.
func LoadStartupProfile(path, mode string) (*YAMLEditor, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("configuration must be a readable regular file")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("cannot read configuration file")
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	var doc, extra yaml.Node
	if dec.Decode(&doc) != nil || doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode || dec.Decode(&extra) != io.EOF {
		return nil, errors.New("configuration must contain exactly one YAML mapping")
	}
	seen := map[string]bool{}
	for i := 0; i < len(doc.Content[0].Content); i += 2 {
		k := doc.Content[0].Content[i]
		if k.Kind != yaml.ScalarNode || seen[k.Value] {
			return nil, errors.New("configuration must have unique scalar keys")
		}
		seen[k.Value] = true
	}
	return &YAMLEditor{path: path, mode: mode, node: &doc}, nil
}

func (e *YAMLEditor) ControllerListen() string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if n := e.readSection("external-controller"); n != nil && n.Kind == yaml.ScalarNode {
		return strings.TrimSpace(n.Value)
	}
	return ""
}

func (e *YAMLEditor) CheckedInboundProxy() (string, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	for _, key := range []string{"mixed-port", "port", "socks-port"} {
		n := e.readSection(key)
		if n == nil {
			continue
		}
		p, err := strconv.ParseUint(strings.TrimSpace(n.Value), 10, 16)
		if n.Kind != yaml.ScalarNode || err != nil {
			return "", fmt.Errorf("invalid %s in auto-proxy configuration", key)
		}
		if p == 0 {
			continue
		}
		scheme := "http"
		if key == "socks-port" {
			scheme = "socks5"
		}
		return fmt.Sprintf("%s://127.0.0.1:%d", scheme, p), nil
	}
	return "", nil
}
