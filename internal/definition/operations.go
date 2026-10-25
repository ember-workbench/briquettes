package definition

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/operations"
)

// validateOperationStep checks advertised capability, workspace ownership, input shapes, and
// complete outcome routing. Graph-wide reference availability is checked separately.
func validateOperationStep(step Step, workers map[string]WorkerDescriptor) error {
	if step.Agent != nil && step.Operation != agent.Operation {
		return fmt.Errorf("agent settings require agent.run")
	}
	c, err := operations.Describe(step.Operation, step.With)
	if err != nil {
		return err
	}
	w, ok := workers[step.Worker]
	if !ok || !slices.Contains(w.Operations, step.Operation) {
		return fmt.Errorf("worker %s cannot run %s", step.Worker, step.Operation)
	}
	if step.Operation == agent.Operation && !execution.ValidID(w.WorkspaceOwner) {
		return fmt.Errorf("worker %s requires a workspace owner for agent.run", step.Worker)
	}

	for key, f := range c.Inputs {
		if _, ok := step.With[key]; !ok && !f.Optional {
			return fmt.Errorf("step %s: missing input %s", step.ID, key)
		}
	}
	for key, b := range step.With {
		f, ok := c.Inputs[key]
		if !ok {
			return fmt.Errorf("step %s: unknown input %s", step.ID, key)
		}
		if (b.From != "") == (len(b.Value) > 0) {
			return fmt.Errorf("step %s: binding %s needs exactly one of from/value", step.ID, key)
		}
		if b.From == "" && len(b.Default) > 0 {
			return fmt.Errorf("literal cannot declare fallback")
		}
		for _, raw := range []json.RawMessage{b.Value, b.Default} {
			if len(raw) > 0 {
				if err := operations.ValidateValue(f.Kind, raw); err != nil {
					return fmt.Errorf("step %s input %s: %w", step.ID, key, err)
				}
			}
		}
	}
	for _, o := range c.Outcomes {
		_, routed := step.Routes[o]
		poll := step.Poll != nil && step.Poll.Outcome == o
		if !routed && !poll {
			return fmt.Errorf("step %s: missing route for %s", step.ID, o)
		}
	}
	for outcome := range step.Routes {
		if !slices.Contains(c.Outcomes, outcome) {
			return fmt.Errorf("step %s: unknown outcome %s", step.ID, outcome)
		}
	}
	if step.Poll != nil && !slices.Contains(c.Outcomes, step.Poll.Outcome) {
		return fmt.Errorf("step %s: operation cannot poll", step.ID)
	}
	return nil
}
