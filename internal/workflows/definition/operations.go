package definition

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

// ValidateStep checks a configured use against its owner's declared contract.
// Graph-wide reference availability is checked separately.
func ValidateStep(step Step, workers map[string]WorkerDescriptor, registry *steps.Registry) error {
	d, err := registry.Resolve(step.Type)
	if err != nil {
		return err
	}
	c := d.Contract
	if step.Conversation != "" && !c.AcceptsAgentSettings {
		return fmt.Errorf("step %s does not accept conversation settings", step.ID)
	}
	if c.RequiresWorkspace && step.Workspace == "" {
		return fmt.Errorf("step %s requires a named workspace", step.ID)
	}
	if !c.RequiresWorkspace && step.Workspace != "" {
		return fmt.Errorf("step %s does not accept a workspace", step.ID)
	}
	if (step.Agent != "" || step.AgentOverrides != nil) && !c.AcceptsAgentSettings {
		return fmt.Errorf("step %s does not accept agent settings", step.ID)
	}
	if c.AcceptsAgentSettings && !steps.ValidID(step.Agent) {
		return fmt.Errorf("step %s requires a named agent", step.ID)
	}
	w, ok := workers[step.Worker]
	if !ok || !slices.Contains(w.Operations, step.Type) {
		return fmt.Errorf("worker %s cannot run %s", step.Worker, step.Type)
	}
	if c.RequiresWorkspace && !steps.ValidID(w.WorkspaceGroup) {
		return fmt.Errorf("worker %s requires a workspace group for %s", step.Worker, step.Type)
	}
	for name, field := range c.Inputs {
		if _, ok := step.With[name]; !ok && !field.Optional {
			return fmt.Errorf("step %s: missing input %s", step.ID, name)
		}
	}
	values := map[string]json.RawMessage{}
	allLiteral := true
	for name, binding := range step.With {
		field, ok := c.Inputs[name]
		if !ok {
			return fmt.Errorf("step %s: unknown input %s", step.ID, name)
		}
		if (binding.From != "") == (len(binding.Value) > 0) {
			return fmt.Errorf("step %s: binding %s needs exactly one of from/value", step.ID, name)
		}
		if binding.From == "" && len(binding.Default) > 0 {
			return fmt.Errorf("literal cannot declare fallback")
		}
		for _, raw := range []json.RawMessage{binding.Value, binding.Default} {
			if len(raw) > 0 {
				if err := field.Type.Validate(raw); err != nil {
					return fmt.Errorf("step %s input %s: %w", step.ID, name, err)
				}
			}
		}
		if binding.From != "" {
			allLiteral = false
		} else {
			values[name] = binding.Value
		}
	}
	if allLiteral {
		if _, err := d.DecodeInput(steps.Invocation{}, values); err != nil {
			return fmt.Errorf("step %s: %w", step.ID, err)
		}
	}
	for _, outcome := range c.Outcomes {
		_, routed := step.Routes[outcome]
		poll := step.Poll != nil && step.Poll.Outcome == outcome
		if !routed && !poll {
			return fmt.Errorf("step %s: missing route for %s", step.ID, outcome)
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
