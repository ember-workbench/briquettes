// Package definition parses, validates, and resolves workflow and worker
// configuration. It uses step type declarations and domain validation without
// performing Git, network, or Temporal operations.
package definition

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"gopkg.in/yaml.v3"
)

// MaxFileSize limits the encoded bytes in a workflow or worker configuration file.
const MaxFileSize = 256 * 1024

// Parse checks one workflow’s YAML/schema and graph shape. Resolve adds
// worker capability and binding validation against deployment descriptors.
func Parse(data []byte) (Definition, error) {
	var d Definition
	if err := DecodeYAML(data, &d); err != nil {
		return d, err
	}
	var err error
	d, err = ResolveWorkspaces(d)
	if err != nil {
		return d, err
	}
	return d, validate(d)
}

// DecodeYAML accepts a deliberately small YAML subset and enforces the JSON schema.
// No YAML-specific types leak into workflow events.
func DecodeYAML(data []byte, out any) error {
	if len(data) > MaxFileSize {
		return fmt.Errorf("configuration exceeds %d bytes", MaxFileSize)
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var root yaml.Node
	if err := dec.Decode(&root); err != nil {
		return fmt.Errorf("decode YAML: %w", err)
	}
	var trailing yaml.Node
	if err := dec.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("configuration must contain exactly one YAML document")
	}
	if err := checkNode(&root); err != nil {
		return err
	}
	var value any
	if err := root.Decode(&value); err != nil {
		return fmt.Errorf("decode YAML values: %w", err)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	strict := json.NewDecoder(bytes.NewReader(encoded))
	strict.DisallowUnknownFields()
	if err := strict.Decode(out); err != nil {
		return fmt.Errorf("configuration schema: %w", err)
	}
	if _, ok := out.(*Definition); ok {
		return validateExplicitPolicies(encoded)
	}
	return nil
}

func validateExplicitPolicies(data []byte) error {
	var presence struct {
		Defaults map[string]json.RawMessage   `json:"defaults"`
		Steps    []map[string]json.RawMessage `json:"steps"`
	}
	if err := json.Unmarshal(data, &presence); err != nil {
		return err
	}
	for _, policy := range append(presence.Steps, presence.Defaults) {
		for _, field := range []string{"attempts", "max_visits", "timeout", "schedule_timeout"} {
			if bytes.Equal(bytes.TrimSpace(policy[field]), []byte("null")) {
				return fmt.Errorf("explicit step policy %s must not be null", field)
			}
		}
	}
	type explicitPolicy struct {
		Attempts  *int    `json:"attempts"`
		MaxVisits *int    `json:"max_visits"`
		Timeout   *string `json:"timeout"`
		Schedule  *string `json:"schedule_timeout"`
	}
	var d struct {
		Defaults explicitPolicy   `json:"defaults"`
		Steps    []explicitPolicy `json:"steps"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		return err
	}
	for _, p := range append(d.Steps, d.Defaults) {
		if (p.Attempts != nil && *p.Attempts <= 0) || (p.MaxVisits != nil && *p.MaxVisits <= 0) || (p.Timeout != nil && *p.Timeout == "") || (p.Schedule != nil && *p.Schedule == "") {
			return fmt.Errorf("explicit step policy values must be positive and nonempty")
		}
	}
	return nil
}

func checkNode(n *yaml.Node) error {
	if n.Kind == yaml.AliasNode || n.Anchor != "" {
		return fmt.Errorf("YAML aliases and anchors are unsupported")
	}
	if n.Kind == yaml.MappingNode {
		keys := map[string]bool{}
		for i := 0; i < len(n.Content); i += 2 {
			k := n.Content[i]
			if k.Tag != "!!str" || keys[k.Value] {
				return fmt.Errorf("invalid or duplicate YAML key %q", k.Value)
			}
			keys[k.Value] = true
		}
	}
	for _, c := range n.Content {
		if err := checkNode(c); err != nil {
			return err
		}
	}
	return nil
}
