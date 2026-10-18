package definition

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/operations"
)

// MaxInputSize limits each submitted workflow input in bytes.
const MaxInputSize = 16 * 1024

const workingBranchDefault = "job.working_branch"

// ValidateLocator checks the bootstrap fields before Git or workflow parsing.
func ValidateLocator(job contracts.Job) error {
	if !namePattern.MatchString(job.Workflow) {
		return fmt.Errorf("invalid or missing workflow name")
	}
	if err := validateInput(contracts.InputTypeRepositoryURL, job.Repository); err != nil {
		return fmt.Errorf("repository: %w", err)
	}
	if !ValidBranch(job.BaseBranch) {
		return fmt.Errorf("invalid or missing base_branch")
	}
	return nil
}

// Resolve validates one supplied definition and freezes its used worker descriptors.
func Resolve(job contracts.Job, d contracts.Definition, source contracts.WorkflowSource, workers map[string]contracts.WorkerDescriptor) (contracts.Execution, error) {
	var e contracts.Execution
	if !contracts.ValidJobID(job.ID) {
		return e, fmt.Errorf("invalid job ID")
	}
	if err := ValidateLocator(job); err != nil {
		return e, err
	}
	if d.Name != job.Workflow {
		return e, fmt.Errorf("workflow name %q does not match requested %q", d.Name, job.Workflow)
	}
	if err := validateDefinition(d, workers); err != nil {
		return e, err
	}
	inputs := job.Inputs
	jobID := job.ID
	normalized := map[string]string{}
	for key, value := range inputs {
		if _, ok := d.Inputs[key]; !ok {
			return e, fmt.Errorf("unknown input %s", key)
		}
		if len(value) > MaxInputSize {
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
			case field.DefaultFrom == workingBranchDefault:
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
	e = contracts.Execution{JobID: jobID, Definition: d, Inputs: normalized,
		Request: contracts.RequestContext{Repository: job.Repository, BaseBranch: job.BaseBranch, Workflow: job.Workflow}, Source: source,
		Workers: map[string]contracts.WorkerDescriptor{}}
	for _, step := range d.Steps {
		e.Workers[step.Worker] = workers[step.Worker]
	}
	return Freeze(e)
}

func validateDefinition(d contracts.Definition, workers map[string]contracts.WorkerDescriptor) error {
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
		if input.DefaultFrom != "" && input.DefaultFrom != workingBranchDefault {
			return fmt.Errorf("unknown computed default %s", input.DefaultFrom)
		}
		switch input.Type {
		case contracts.InputTypeString, contracts.InputTypeURL, contracts.InputTypeRepositoryURL, contracts.InputTypeGitBranch:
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
		if err := operations.ValidateStep(s, workers); err != nil {
			return fmt.Errorf("step %s: %w", s.ID, err)
		}
	}
	return validateBindings(d)
}

func validateInput(kind, value string) error {
	switch kind {
	case contracts.InputTypeString:
		return nil
	case contracts.InputTypeURL, contracts.InputTypeRepositoryURL:
		u, err := url.Parse(value)
		if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
			return fmt.Errorf("expected an absolute HTTP(S) URL without credentials")
		}
		if kind == contracts.InputTypeRepositoryURL {
			parts := strings.Split(strings.Trim(u.Path, "/"), "/")
			if u.Scheme != "https" || u.Host != "github.com" || len(parts) != 2 || parts[0] == "" || parts[1] == "" || u.RawQuery != "" || u.Fragment != "" {
				return fmt.Errorf("expected a canonical GitHub HTTPS repository URL")
			}
		}
	case contracts.InputTypeGitBranch:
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
