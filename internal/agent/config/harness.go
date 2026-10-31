package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

// Validate checks native settings and the harness's default MCP selection.
func (h Harness) Validate(servers map[string]MCPServer) error {
	codex, claude, err := h.nativeOptions()
	if err != nil {
		return err
	}
	if err := validateExecution(h.Type, claude, codex); err != nil {
		return err
	}
	return validateSelection(h.Tools, servers)
}

func (h Harness) nativeOptions() (*CodexOptions, *ClaudeOptions, error) {
	var options any
	switch h.Type {
	case HarnessCodex:
		options = &CodexOptions{}
	case HarnessClaude:
		options = &ClaudeOptions{}
	case HarnessMock:
		if len(h.Settings) != 0 {
			return nil, nil, fmt.Errorf("mock harness does not accept native settings")
		}
		return nil, nil, nil
	default:
		return nil, nil, fmt.Errorf("unsupported harness %q", h.Type)
	}
	if len(h.Settings) != 0 {
		decoder := json.NewDecoder(bytes.NewReader(h.Settings))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(options); err != nil {
			return nil, nil, fmt.Errorf("%s harness settings: %w", h.Type, err)
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			return nil, nil, fmt.Errorf("%s harness settings must contain one object", h.Type)
		}
	}
	switch value := options.(type) {
	case *CodexOptions:
		resolved := value.WithDefaults()
		return &resolved, nil, nil
	case *ClaudeOptions:
		resolved := value.WithDefaults()
		return nil, &resolved, nil
	}
	return nil, nil, fmt.Errorf("unsupported harness settings")
}
