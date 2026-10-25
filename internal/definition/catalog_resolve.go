package definition

import (
	"encoding/json"
	"fmt"
	"maps"

	"github.com/ember-workbench/briquettes/internal/operations"
)

const ConfigurationSourceKind = "configuration"

// ResolveSubmission applies deployment-owned context before validating declared inputs.
func (c *Catalog) ResolveSubmission(jobID, repositoryID, workflowID string, inputs map[string]string) (Execution, error) {
	var empty Execution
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
	for _, key := range []string{operations.FieldRepository, operations.FieldBaseBranch} {
		if _, exists := inputs[key]; exists {
			return empty, fmt.Errorf("input %s is supplied by repository configuration", key)
		}
	}
	for i := range d.Steps {
		if text, exists := binding.Instructions[d.Steps[i].ID]; exists {
			data, err := json.Marshal(text)
			if err != nil {
				return empty, err
			}
			d.Steps[i].With[operations.FieldInstructions] = operations.Binding{Value: data}
		}
	}
	values := maps.Clone(inputs)
	if values == nil {
		values = map[string]string{}
	}
	if _, exists := d.Inputs[operations.FieldRepository]; exists {
		values[operations.FieldRepository] = r.URL
	}
	if _, exists := d.Inputs[operations.FieldBaseBranch]; exists {
		values[operations.FieldBaseBranch] = r.BaseBranch
	}
	e, err := Resolve(jobID, binding.Template, values, d, WorkflowSource{Kind: ConfigurationSourceKind, ConfigDigest: c.digest, Path: binding.Template + YAMLExtension}, c.Workers())
	if err != nil {
		return empty, err
	}
	e.AgentSettings, err = c.resolveAgents(d)
	if err != nil {
		return empty, err
	}
	e.RepositoryID = repositoryID
	e.Request.Workflow = workflowID
	return Freeze(e)
}
