package definition

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/pkg/git"
	"github.com/ember-workbench/briquettes/pkg/github"
)

// MaxInputSize bounds the encoded workflow input map.
const MaxInputSize = 16 * 1024

// ValidName reports whether a configuration identifier has the supported shape and length.
func ValidName(value string) bool { return namePattern.MatchString(value) }

// ValidateRequest checks the requested workflow identifier.
func ValidateRequest(workflow string) error {
	if !ValidName(workflow) {
		return fmt.Errorf("invalid or missing workflow name")
	}
	return nil
}

// ValidateLocator checks a workflow name, repository URL and base branch.
func ValidateLocator(workflow, repository, baseBranch string) error {
	if err := ValidateRequest(workflow); err != nil {
		return err
	}
	if err := validateInput(InputTypeRepositoryURL, repository); err != nil {
		return err
	}
	if !git.ValidBranch(baseBranch) {
		return fmt.Errorf("invalid or missing base_branch")
	}
	return nil
}

// ValidateInputs applies declared defaults and rejects unknown, missing or invalid workflow inputs.
func ValidateInputs(inputs map[string]string, d Definition) (map[string]string, error) {
	normalized := map[string]string{}
	for key, value := range inputs {
		if _, ok := d.Inputs[key]; !ok {
			return nil, fmt.Errorf("unknown input %s", key)
		}
		if len(value) > MaxInputSize {
			return nil, fmt.Errorf("input %s exceeds 16 KiB", key)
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
			}
		}
		if !exists {
			if field.Required {
				return nil, fmt.Errorf("missing required input %s", key)
			}
			continue
		}
		if field.Required && strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("input %s is blank", key)
		}
		if err := validateInput(field.Type, value); err != nil {
			return nil, fmt.Errorf("input %s: %w", key, err)
		}
		normalized[key] = value
	}
	return normalized, nil
}

// Validate checks the graph and typed bindings against advertised workers and registered steps.
func Validate(d Definition, workers map[string]WorkerDescriptor, registry *steps.Registry) error {
	var err error
	d, err = ResolveWorkspaces(d)
	if err != nil {
		return err
	}
	if err := validate(d); err != nil {
		return err
	}
	if err := validateWorkspaces(d, workers); err != nil {
		return err
	}
	for name, input := range d.Inputs {
		if !namePattern.MatchString(name) {
			return fmt.Errorf("invalid input name %s", name)
		}
		switch input.Type {
		case InputTypeString, InputTypeURL, InputTypeRepositoryURL, InputTypeGitBranch:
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
		if err := ValidateStep(s, workers, registry); err != nil {
			return fmt.Errorf("step %s: %w", s.ID, err)
		}
	}
	return validateBindings(d, registry)
}

func validateInput(kind, value string) error {
	switch kind {
	case InputTypeString:
		return nil
	case InputTypeURL, InputTypeRepositoryURL:
		u, err := url.Parse(value)
		if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
			return fmt.Errorf("expected an absolute HTTP(S) URL without credentials")
		}
		if kind == InputTypeRepositoryURL {
			u, err := github.ParseURL(value)
			if err != nil {
				return fmt.Errorf("expected a canonical GitHub HTTPS repository URL")
			}
			parts := strings.Split(strings.Trim(u.Path, "/"), "/")
			if len(parts) != 2 || parts[0] == "" || parts[1] == "" || u.RawQuery != "" || u.Fragment != "" {
				return fmt.Errorf("expected a canonical GitHub HTTPS repository URL")
			}
		}

	case InputTypeGitBranch:
		if !git.ValidBranch(value) {
			return fmt.Errorf("invalid Git branch")
		}
	}
	return nil
}
