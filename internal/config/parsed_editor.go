package config

// ParseModeEditor builds an editor from a particular file generation. Its
// callers can take projections or use it for staging without rereading a path
// that another process might already have replaced.
func ParseModeEditor(path, mode string, data []byte) (*YAMLEditor, error) {
	doc, err := parseMapping(data)
	if err != nil {
		return nil, err
	}
	return &YAMLEditor{path: path, mode: mode, node: doc}, nil
}

// ResetDocument starts a serialized edit from known bytes, so validation,
// staging and recovery use the exact same base even if the path is replaced.
func (e *YAMLEditor) ResetDocument(data []byte) error {
	node, err := parseMapping(data)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.node = node
	return nil
}
