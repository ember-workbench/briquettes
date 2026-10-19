package operations

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/githubci"
	"github.com/ember-workbench/briquettes/internal/githubpr"
	"github.com/ember-workbench/briquettes/internal/workflowpath"
)

// ResolveBinding reads declared inputs, the incoming result, or a named step’s
// latest output. It reports absence separately so optional inputs stay optional.
func ResolveBinding(b Binding, state BindingState) (json.RawMessage, bool, error) {
	if b.From == "" {
		return b.Value, len(b.Value) > 0, nil
	}
	parts := strings.Split(b.From, ".")
	var raw json.RawMessage
	var ok bool
	switch {
	case len(parts) == 2 && parts[0] == ReferenceRequest:
		var value string
		switch parts[1] {
		case FieldWorkflow:
			value = state.Workflow
		default:
			return nil, false, fmt.Errorf("invalid request reference %q", b.From)
		}
		raw, _ = json.Marshal(value)
		ok = true
	case len(parts) == 2 && parts[0] == ReferenceInputs:
		var value string
		value, ok = state.Inputs[parts[1]]
		if ok {
			raw, _ = json.Marshal(value)
		}
	case len(parts) == 2 && parts[0] == ReferenceIncoming:
		raw, ok = state.Incoming.Exports[parts[1]]
	case len(parts) == 3 && parts[0] == ReferenceSteps:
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
// preserves the supplied invocation identity from the frozen execution. The any return value
// exists only at the Temporal SDK boundary; it is never an arbitrary task payload.
func BuildInput(operation string, bindings map[string]Binding, inv execution.Invocation, state BindingState) (Contract, any, error) {
	c, err := Describe(operation, bindings)
	if err != nil {
		return Contract{}, nil, err
	}
	values := map[string]json.RawMessage{}
	for key, b := range bindings {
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
			return Contract{}, nil, fmt.Errorf("missing input %s at %s", key, inv.StepID)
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
	switch c.Activity {
	case githubpr.ActivityName:
		var v githubpr.Input
		err = json.Unmarshal(encoded, &v)
		v.Invocation = inv
		return c, v, err
	case githubci.ActivityName:
		var v githubci.Input
		err = json.Unmarshal(encoded, &v)
		v.Invocation = inv
		return c, v, err
	default:
		var context agent.AgentContext
		if err = json.Unmarshal(encoded, &context); err != nil {
			return Contract{}, nil, err
		}
		// Activity inputs use repository-relative paths; declarations stay relative
		// to the selected workflow folder. The worker reads them from its checkout.
		for i, name := range context.InstructionFiles {
			context.InstructionFiles[i] = workflowpath.Directory(state.Workflow) + "/" + name
		}
		switch c.Activity {
		case agent.ImplementActivity:
			return c, agent.ImplementationInput{Invocation: inv, AgentContext: context}, nil
		case agent.AgentReviewActivity:
			return c, agent.AgentReviewInput{Invocation: inv, AgentContext: context}, nil
		case agent.ReportActivity:
			return c, agent.ReportInput{Invocation: inv, AgentContext: context}, nil
		}
	}
	return Contract{}, nil, fmt.Errorf("unknown activity %s", c.Activity)
}
