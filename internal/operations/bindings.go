package operations

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ember-workbench/briquettes/internal/contracts"
)

// ResolveBinding reads declared inputs, the incoming result, or a named step’s
// latest output. It reports absence separately so optional inputs stay optional.
func ResolveBinding(b contracts.Binding, state contracts.BindingState) (json.RawMessage, bool, error) {
	if b.From == "" {
		return b.Value, len(b.Value) > 0, nil
	}
	parts := strings.Split(b.From, ".")
	var raw json.RawMessage
	var ok bool
	switch {
	case len(parts) == 2 && parts[0] == contracts.ReferenceRequest:
		var value string
		switch parts[1] {
		case contracts.FieldWorkflow:
			value = state.Request.Workflow
		default:
			return nil, false, fmt.Errorf("invalid request reference %q", b.From)
		}
		raw, _ = json.Marshal(value)
		ok = true
	case len(parts) == 2 && parts[0] == contracts.ReferenceInputs:
		var value string
		value, ok = state.Inputs[parts[1]]
		if ok {
			raw, _ = json.Marshal(value)
		}
	case len(parts) == 2 && parts[0] == contracts.ReferenceIncoming:
		raw, ok = state.Incoming.Exports[parts[1]]
	case len(parts) == 3 && parts[0] == contracts.ReferenceSteps:
		raw, ok = state.Outputs[parts[1]].Exports[parts[2]]
	default:
		return nil, false, fmt.Errorf("invalid reference %q", b.From)
	}
	if !ok && len(b.Default) > 0 {
		return b.Default, true, nil
	}
	return raw, ok, nil
}

// BuildInput resolves bindings into the operation’s concrete request type and
// adds worker identity from the frozen execution. The any return value
// exists only at the Temporal SDK boundary; it is never an arbitrary task payload.
func BuildInput(step contracts.Step, inv contracts.Invocation, state contracts.BindingState) (Contract, any, error) {
	c, err := Describe(step)
	if err != nil {
		return Contract{}, nil, err
	}
	values := map[string]json.RawMessage{}
	for key, b := range step.With {
		field, known := c.Inputs[key]
		if !known {
			return Contract{}, nil, fmt.Errorf("unknown input %s", key)
		}
		raw, ok, err := ResolveBinding(b, state)
		if err != nil {
			return Contract{}, nil, err
		}
		if !ok {
			if field.Optional {
				continue
			}
			return Contract{}, nil, fmt.Errorf("missing input %s at %s", key, step.ID)
		}
		if err := ValidateValue(field.Kind, raw); err != nil {
			return Contract{}, nil, err
		}
		values[key] = raw
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return Contract{}, nil, err
	}
	inv.WorkerID = step.Worker
	inv.WorkerRevision = state.Workers[step.Worker].Revision
	switch c.Activity {
	case contracts.CreateGitHubPRActivity:
		var v contracts.PRInput
		err = json.Unmarshal(encoded, &v)
		v.Invocation = inv
		return c, v, err
	case contracts.InspectGitHubCIActivity:
		var v contracts.CIInput
		err = json.Unmarshal(encoded, &v)
		v.Invocation = inv
		return c, v, err
	default:
		var context contracts.AgentContext
		if err = json.Unmarshal(encoded, &context); err != nil {
			return Contract{}, nil, err
		}
		switch c.Activity {
		case contracts.ImplementActivity:
			return c, contracts.ImplementationInput{Invocation: inv, AgentContext: context}, nil
		case contracts.AgentReviewActivity:
			return c, contracts.AgentReviewInput{Invocation: inv, AgentContext: context}, nil
		case contracts.ReportActivity:
			return c, contracts.ReportInput{Invocation: inv, AgentContext: context}, nil
		}
	}
	return Contract{}, nil, fmt.Errorf("unknown activity %s", c.Activity)
}
