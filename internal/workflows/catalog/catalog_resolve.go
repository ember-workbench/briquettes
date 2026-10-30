package catalog

import (
	"fmt"
	"maps"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	"github.com/ember-workbench/briquettes/internal/workflows/executions"
)

// ConfigurationSourceKind identifies a snapshot resolved from configured workflow templates.
const ConfigurationSourceKind = "configuration"

// RepositoryInput names the workflow input injected from the configured repository URL.
const RepositoryInput = "repository"

// BaseBranchInput names the workflow input injected from the configured base branch.
const BaseBranchInput = "base_branch"

// UserInputs omits values supplied by repository configuration.
func UserInputs(d definition.Definition) map[string]definition.InputDeclaration {
	inputs := maps.Clone(d.Inputs)
	delete(inputs, RepositoryInput)
	delete(inputs, BaseBranchInput)
	return inputs
}

// ResolveSubmission applies deployment-owned context before validating declared inputs.
func (c *Catalog) ResolveSubmission(executionID, repositoryID, workflowID string, inputs map[string]string) (executions.Snapshot, error) {
	var empty executions.Snapshot
	r, ok := c.Repository(repositoryID)
	if !ok {
		return empty, fmt.Errorf("unknown repository %q", repositoryID)
	}
	binding, enabled := r.Workflows[workflowID]
	if !enabled {
		return empty, fmt.Errorf("workflow %q is not enabled for repository %q", workflowID, repositoryID)
	}
	d, ok := c.Template(binding.Template)
	if !ok {
		return empty, fmt.Errorf("unknown workflow %q", workflowID)
	}
	for _, key := range []string{RepositoryInput, BaseBranchInput} {
		if _, exists := inputs[key]; exists {
			return empty, fmt.Errorf("input %s is supplied by repository configuration", key)
		}
	}
	for i := range d.Steps {
		if text, exists := binding.Instructions[d.Steps[i].ID]; exists {
			descriptor, err := c.registry.Resolve(d.Steps[i].Operation, d.Steps[i].With)
			if err != nil {
				return empty, err
			}
			if descriptor.ApplyInstructions == nil {
				return empty, fmt.Errorf("step %s does not accept instruction overrides", d.Steps[i].ID)
			}
			if err := descriptor.ApplyInstructions(d.Steps[i].With, text); err != nil {
				return empty, err
			}
		}
	}
	values := maps.Clone(inputs)
	if values == nil {
		values = map[string]string{}
	}
	if _, exists := d.Inputs[RepositoryInput]; exists {
		values[RepositoryInput] = r.URL
	}
	if _, exists := d.Inputs[BaseBranchInput]; exists {
		values[BaseBranchInput] = r.BaseBranch
	}
	e, err := Resolve(executionID, binding.Template, values, d, executions.WorkflowSource{Kind: ConfigurationSourceKind, ConfigDigest: c.digest, Path: binding.Template + YAMLExtension}, c.Workers(), c.registry)
	if err != nil {
		return empty, err
	}
	e.AgentSettings, err = c.resolveAgents(d)
	if err != nil {
		return empty, err
	}
	e.RepositoryID = repositoryID
	e.Request.Workflow = workflowID
	return executions.Freeze(e)
}
