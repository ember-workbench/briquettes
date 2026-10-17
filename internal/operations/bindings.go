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
	case len(parts) == 2 && parts[0] == "inputs":
		var value string
		value, ok = state.Inputs[parts[1]]
		if ok {
			raw, _ = json.Marshal(value)
		}
	case len(parts) == 2 && parts[0] == "incoming":
		raw, ok = state.Incoming.Exports[parts[1]]
	case len(parts) == 3 && parts[0] == "steps":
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
// adds worker/persona identity from the frozen execution. The any return value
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
	case "PrepareWorkspaceV1":
		var v contracts.PrepareInput
		err = json.Unmarshal(encoded, &v)
		v.Invocation = inv
		return c.Activity, v, err
	case "CommitWorkspaceV1":
		var v contracts.CommitInput
		err = json.Unmarshal(encoded, &v)
		v.Invocation = inv
		return c.Activity, v, err
	case "PushCandidateV1":
		var v contracts.PushInput
		err = json.Unmarshal(encoded, &v)
		v.Invocation = inv
		return c.Activity, v, err
	case "ExportPatchV1":
		var v contracts.ExportInput
		err = json.Unmarshal(encoded, &v)
		v.Invocation = inv
		return c.Activity, v, err
	case "CreateGitHubPRV1":
		var v contracts.PRInput
		err = json.Unmarshal(encoded, &v)
		v.Invocation = inv
		return c.Activity, v, err
	case "InspectGitHubCIV2":
		var v contracts.CommitCIInput
		err = json.Unmarshal(encoded, &v)
		v.Invocation = inv
		return c.Activity, v, err
	case "InspectGitHubCIV1":
		var v contracts.CIInput
		err = json.Unmarshal(encoded, &v)
		v.Invocation = inv
		return c.Activity, v, err
	default:
		var context contracts.AgentContext
		if err = json.Unmarshal(encoded, &context); err != nil {
			return "", nil, err
		}
		p := state.Personas[step.Persona]
		context.PersonaInstructions = p.Instructions
		id := contracts.AgentIdentity{PersonaID: p.ID, PersonaRevision: p.Revision}
		switch c.Activity {
		case "ImplementV1":
			return c.Activity, contracts.ImplementationInput{Invocation: inv, AgentIdentity: id, AgentContext: context}, nil
		case "ReviewV1":
			return c.Activity, contracts.AgentReviewInput{Invocation: inv, AgentIdentity: id, AgentContext: context}, nil
		case "ReportV1":
			return c.Activity, contracts.ReportInput{Invocation: inv, AgentIdentity: id, AgentContext: context}, nil
		}
	}
	return "", nil, fmt.Errorf("unknown activity %s", c.Activity)
}
