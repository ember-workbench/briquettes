package definition

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"example.com/software-factory/internal/contracts"
	"example.com/software-factory/internal/operations"
)

func (c *Catalog) Resolve(jobID, workflowName string, inputs map[string]string) (contracts.Execution, error) {
	var e contracts.Execution
	if !contracts.ValidJobID(jobID) {
		return e, fmt.Errorf("invalid job ID")
	}
	d, ok := c.workflows[workflowName]
	if !ok {
		return e, fmt.Errorf("unknown workflow %q", workflowName)
	}
	if err := c.validateDefinition(d); err != nil {
		return e, err
	}
	normalized := map[string]string{}
	for key, value := range inputs {
		if _, ok := d.Inputs[key]; !ok {
			return e, fmt.Errorf("unknown input %s", key)
		}
		if len(value) > 16*1024 {
			return e, fmt.Errorf("input %s exceeds 16 KiB", key)
		}
		normalized[key] = value
	}
	for key, field := range d.Inputs {
		value, exists := normalized[key]
		if !exists {
			switch {
			case field.Default != nil:
				value = *field.Default
				exists = true
			case field.DefaultFrom == "job.working_branch":
				value = "factory/" + jobID
				exists = true
			}
		}
		if !exists {
			if field.Required {
				return e, fmt.Errorf("missing required input %s", key)
			}
			continue
		}
		if field.Required && strings.TrimSpace(value) == "" {
			return e, fmt.Errorf("input %s is blank", key)
		}
		if err := validateInput(field.Type, value); err != nil {
			return e, fmt.Errorf("input %s: %w", key, err)
		}
		normalized[key] = value
	}
	e = contracts.Execution{JobID: jobID, Definition: d, Inputs: normalized, Workers: map[string]contracts.WorkerDescriptor{}, Personas: map[string]contracts.PersonaDescriptor{}}
	for _, s := range d.Steps {
		e.Workers[s.Worker] = c.workers[s.Worker]
		if s.Persona != "" {
			e.Personas[s.Persona] = c.personas[s.Persona]
		}
	}
	// Round-trip both freezes all nested maps/slices and yields deterministic JSON
	// hashing independent of map iteration or configuration filenames.
	encoded, err := json.Marshal(e)
	if err != nil {
		return e, err
	}
	if len(encoded) > 1024*1024 {
		return e, fmt.Errorf("resolved snapshot exceeds 1 MiB")
	}
	sum := sha256.Sum256(encoded)
	var frozen contracts.Execution
	if err := json.Unmarshal(encoded, &frozen); err != nil {
		return e, err
	}
	frozen.Digest = hex.EncodeToString(sum[:])
	return frozen, nil
}

func (c *Catalog) validateDefinition(d contracts.Definition) error {
	if err := validate(d); err != nil {
		return err
	}
	for name, input := range d.Inputs {
		if !namePattern.MatchString(name) {
			return fmt.Errorf("invalid input name %s", name)
		}
		if input.Default != nil && input.DefaultFrom != "" {
			return fmt.Errorf("input %s has multiple defaults", name)
		}
		if input.DefaultFrom != "" && input.DefaultFrom != "job.working_branch" {
			return fmt.Errorf("unknown computed default %s", input.DefaultFrom)
		}
		switch input.Type {
		case "string", "url", "repository_url", "git_branch":
		default:
			return fmt.Errorf("unknown input type %s", input.Type)
		}
		if input.Default != nil {
			if err := validateInput(input.Type, *input.Default); err != nil {
				return err
			}
		}
	}
	for _, s := range d.Steps {
		if err := operations.ValidateStep(s, c.workers, c.personas); err != nil {
			return fmt.Errorf("step %s: %w", s.ID, err)
		}
	}
	return validateBindings(d)
}

func validateInput(kind, value string) error {
	switch kind {
	case "string":
		return nil
	case "url", "repository_url":
		u, err := url.Parse(value)
		if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
			return fmt.Errorf("expected an absolute HTTP(S) URL without credentials")
		}
		if kind == "repository_url" {
			parts := strings.Split(strings.Trim(u.Path, "/"), "/")
			if u.Scheme != "https" || u.Host != "github.com" || len(parts) != 2 || parts[0] == "" || parts[1] == "" || u.RawQuery != "" || u.Fragment != "" {
				return fmt.Errorf("expected a canonical GitHub HTTPS repository URL")
			}
		}
	case "git_branch":
		if !ValidBranch(value) {
			return fmt.Errorf("invalid Git branch")
		}
	}
	return nil
}

// ValidBranch mirrors Git's branch-ref restrictions without invoking a process
// while loading workflow configuration.
func ValidBranch(value string) bool {
	if value == "" || value == "HEAD" || strings.HasPrefix(value, "-") || strings.HasPrefix(value, "/") || strings.HasSuffix(value, "/") || strings.HasSuffix(value, ".") || strings.Contains(value, "..") || strings.Contains(value, "@{") || strings.Contains(value, "//") {
		return false
	}
	for _, r := range value {
		if r <= 32 || r == 127 || strings.ContainsRune(`~^:?*[\`, r) {
			return false
		}
	}
	for _, part := range strings.Split(value, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}
