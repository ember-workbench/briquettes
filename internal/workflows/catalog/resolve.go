package catalog

import (
	"fmt"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	"github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

// Resolve validates workflow inputs and worker bindings, then freezes the selected execution.
func Resolve(id, workflow string, inputs map[string]string, d definition.Definition, source executions.WorkflowSource, workers map[string]definition.WorkerDescriptor, registry *steps.Registry) (executions.Snapshot, error) {
	var empty executions.Snapshot
	var err error
	d, err = definition.ResolveWorkspaces(d)
	if err != nil {
		return empty, err
	}
	if !steps.ValidID(id) {
		return empty, fmt.Errorf("invalid execution ID")
	}
	if err := definition.ValidateRequest(workflow); err != nil {
		return empty, err
	}
	if d.Name != workflow {
		return empty, fmt.Errorf("workflow name %q does not match requested %q", d.Name, workflow)
	}
	if err := definition.Validate(d, workers, registry); err != nil {
		return empty, err
	}
	values, err := definition.ValidateInputs(inputs, d)
	if err != nil {
		return empty, err
	}
	e := executions.Snapshot{ExecutionID: id, Definition: d, Inputs: values, Request: executions.RequestContext{Workflow: workflow}, Source: source, Workers: map[string]definition.WorkerDescriptor{}}
	for _, step := range d.Steps {
		e.Workers[step.Worker] = workers[step.Worker]
	}
	return executions.Freeze(e)
}
