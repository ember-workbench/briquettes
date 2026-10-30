package definition

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

// ResolveBinding resolves a literal or reference, applying a default only when the reference is absent.
func ResolveBinding(b steps.Binding, state steps.BindingState) (json.RawMessage, bool, error) {
	if b.From == "" {
		return b.Value, len(b.Value) > 0, nil
	}
	parts := strings.Split(b.From, ".")
	var raw json.RawMessage
	var ok bool
	switch {
	case len(parts) == 2 && parts[0] == steps.ReferenceRequest:
		var value string
		switch parts[1] {
		case steps.FieldWorkflow:
			value = state.Workflow
		default:
			return nil, false, fmt.Errorf("invalid request reference %q", b.From)
		}
		raw, _ = json.Marshal(value)
		ok = true
	case len(parts) == 2 && parts[0] == steps.ReferenceInputs:
		var value string
		value, ok = state.Inputs[parts[1]]
		if ok {
			raw, _ = json.Marshal(value)
		}
	case len(parts) == 2 && parts[0] == steps.ReferenceIncoming:
		raw, ok = state.Incoming.Exports[parts[1]]
	case len(parts) == 3 && parts[0] == steps.ReferenceSteps:
		raw, ok = state.Outputs[parts[1]].Exports[parts[2]]
	default:
		return nil, false, fmt.Errorf("invalid reference %q", b.From)
	}
	if !ok && len(b.Default) > 0 {
		return b.Default, true, nil
	}
	return raw, ok, nil
}

// BuildInput resolves bindings and asks the selected descriptor to construct its typed input.
func BuildInput(operation string, bindings map[string]steps.Binding, inv steps.Invocation, state steps.BindingState, registry *steps.Registry) (steps.Descriptor, any, error) {
	descriptor, err := registry.Resolve(operation, bindings)
	if err != nil {
		return descriptor, nil, err
	}
	values := map[string]json.RawMessage{}
	for name, binding := range bindings {
		if _, known := descriptor.Contract.Inputs[name]; !known {
			return descriptor, nil, fmt.Errorf("unknown input %s", name)
		}
		raw, ok, err := ResolveBinding(binding, state)
		if err != nil {
			return descriptor, nil, err
		}
		if ok {
			values[name] = raw
		}
	}
	input, err := descriptor.DecodeInput(inv, values)
	return descriptor, input, err
}
