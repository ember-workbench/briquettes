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
		case contracts.FieldRepository:
			value = state.Request.Repository
		case contracts.FieldBaseBranch:
			value = state.Request.BaseBranch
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
func BuildInput(step contracts.Step, inv contracts.Invocation, state contracts.BindingState) (string, any, error) {
	c, err := Describe(step)
	if err != nil {
		return "", nil, err
	}
	values := map[string]json.RawMessage{}
	for key, b := range step.With {
		field, known := c.Inputs[key]
		if !known {
			return "", nil, fmt.Errorf("unknown input %s", key)
		}
		raw, ok, err := ResolveBinding(b, state)
		if err != nil {
			return "", nil, err
		}
		if !ok {
			if field.Optional {
				continue
			}
			return "", nil, fmt.Errorf("missing input %s at %s", key, step.ID)
		}
		if err := ValidateValue(field.Kind, raw); err != nil {
			return "", nil, err
		}
		values[key] = raw
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return "", nil, err
	}
	inv.WorkerID = step.Worker
	inv.WorkerRevision = state.Workers[step.Worker].Revision
	switch c.Activity {
	case contracts.CheckoutActivity:
		var v contracts.CheckoutInput
		err = json.Unmarshal(encoded, &v)
		v.Invocation = inv
		return c.Activity, v, err
	case contracts.CommitWorkspaceActivity:
		var v contracts.CommitInput
		err = json.Unmarshal(encoded, &v)
		v.Invocation = inv
		return c.Activity, v, err
	case contracts.PushCandidateActivity:
		var v contracts.PushInput
		err = json.Unmarshal(encoded, &v)
		v.Invocation = inv
		return c.Activity, v, err
	case contracts.ExportPatchActivity:
		var v contracts.ExportInput
		err = json.Unmarshal(encoded, &v)
		v.Invocation = inv
		return c.Activity, v, err
	case contracts.CreateGitHubPRActivity:
		var v contracts.PRInput
		err = json.Unmarshal(encoded, &v)
		v.Invocation = inv
		return c.Activity, v, err
	case contracts.InspectGitHubCommitCIActivity:
		var v contracts.CommitCIInput
		err = json.Unmarshal(encoded, &v)
		v.Invocation = inv
		return c.Activity, v, err
	case contracts.InspectGitHubCIActivity:
		var v contracts.CIInput
		err = json.Unmarshal(encoded, &v)
		v.Invocation = inv
		return c.Activity, v, err
	default:
		var context contracts.AgentContext
		if err = json.Unmarshal(encoded, &context); err != nil {
			return "", nil, err
		}
		switch c.Activity {
		case contracts.ImplementActivity:
			return c.Activity, contracts.ImplementationInput{Invocation: inv, AgentContext: context}, nil
		case contracts.AgentReviewActivity:
			return c.Activity, contracts.AgentReviewInput{Invocation: inv, AgentContext: context}, nil
		case contracts.ReportActivity:
			return c.Activity, contracts.ReportInput{Invocation: inv, AgentContext: context}, nil
		}
	}
	return "", nil, fmt.Errorf("unknown activity %s", c.Activity)
}
