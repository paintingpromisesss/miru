package config

import (
	"fmt"
	"gopkg.in/yaml.v3"
	"os"
)

// Reload the editable source, not Nikki's generated runtime config.
func (e *YAMLEditor) ReloadFromDisk() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	b, err := os.ReadFile(e.path)
	if err != nil {
		return err
	}
	return e.reloadBytesLocked(b)
}

func (e *YAMLEditor) reloadBytesLocked(b []byte) error {
	n, err := parseMapping(b)
	if err != nil {
		return err
	}
	e.node = n
	return nil
}

func parseMapping(b []byte) (*yaml.Node, error) {
	var n yaml.Node
	if err := yaml.Unmarshal(b, &n); err != nil {
		return nil, err
	}
	if len(n.Content) == 0 {
		n = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	if n.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("expected YAML mapping")
	}
	return &n, nil
}
func (e *YAMLEditor) Restore(b []byte) error {
	return e.RestoreIf(b, nil)
}

func (e *YAMLEditor) RestoreIf(b []byte, beforeCommit func() error) error {
	n, err := parseMapping(b)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := AtomicBytesIf(e.path, b, beforeCommit); err != nil {
		return err
	}
	e.node = n
	return nil
}
