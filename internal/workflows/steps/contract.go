// Package steps defines the common protocol for independently owned workflow steps.
package steps

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
)

// ResultLimit bounds the encoded result returned by one step.
const ResultLimit = 64 * 1024

// ValueType validates the JSON shape and owner-defined meaning of a contract value.
type ValueType interface {
	Name() string
	Validate(json.RawMessage) error
}

type valueType[T any] struct {
	name     string
	validate func(T) error
}

// Name returns the stable type name used to compare binding contracts.
func (v valueType[T]) Name() string { return v.name }

// Validate decodes a typed value and applies its owner's semantic validation.
func (v valueType[T]) Validate(raw json.RawMessage) error {
	var value T
	if err := Decode(raw, &value); err != nil {
		return fmt.Errorf("expected %s: %w", v.name, err)
	}
	if v.validate != nil {
		return v.validate(value)
	}
	return nil
}

// JSONType keeps shape and semantic validation with the type's owner.
func JSONType[T any](name string, validate func(T) error) ValueType {
	return valueType[T]{name, validate}
}

// String accepts non-null JSON strings, including the empty string.
var String = JSONType[string]("string", nil)

// Decode rejects null, unknown fields and trailing values rather than silently
// accepting a partially decoded input. Required fields are checked separately.
func Decode(raw json.RawMessage, value any) error {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return fmt.Errorf("null is not an input value")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(value); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("expected exactly one JSON value")
	}
	return nil
}

// Field declares an input's value type and whether it may be omitted.
type Field struct {
	Type     ValueType
	Optional bool
}

// Contract declares a step's inputs, outputs, outcomes and required worker capabilities.
type Contract struct {
	Inputs               map[string]Field
	Outputs              map[string]ValueType
	Outcomes             []string
	RequiresWorkspace    bool
	AcceptsAgentSettings bool
}

// ValidateInputs rejects missing required inputs, unknown fields and invalid values.
func (c Contract) ValidateInputs(values map[string]json.RawMessage) error {
	for name, field := range c.Inputs {
		raw, ok := values[name]
		if !ok {
			if field.Optional {
				continue
			}
			return fmt.Errorf("missing input %s", name)
		}
		if field.Type == nil {
			return fmt.Errorf("input %s has no type", name)
		}
		if err := field.Type.Validate(raw); err != nil {
			return fmt.Errorf("input %s: %w", name, err)
		}
	}
	for name := range values {
		if _, ok := c.Inputs[name]; !ok {
			return fmt.Errorf("unknown input %s", name)
		}
	}
	return nil
}

// Descriptor supplies one owner's typed translation. Select identifies literal
// configuration choices without teaching shared code the meaning of a variant.
type Descriptor struct {
	OutcomeState      func(string) CompletionState
	Phases            []Phase
	Operation         string
	Select            map[string]string
	Contract          Contract
	Input             func(Invocation, map[string]json.RawMessage) (any, error)
	ValidateResult    func(Result) error
	ApplyInstructions func(map[string]Binding, string) error
}

// DecodeInput validates supplied fields and constructs the owner's typed activity input.
func (d Descriptor) DecodeInput(inv Invocation, values map[string]json.RawMessage) (any, error) {
	if err := d.Contract.ValidateInputs(values); err != nil {
		return nil, err
	}
	if d.Input == nil {
		return nil, fmt.Errorf("step %s has no input decoder", d.Operation)
	}
	values = maps.Clone(values)
	for name, want := range d.Select {
		var selected string
		if err := Decode(values[name], &selected); err != nil || selected != want {
			return nil, fmt.Errorf("invalid literal selector %s", name)
		}
		delete(values, name)
	}
	return d.Input(inv, values)
}

// DecodeResult validates a flat activity result and separates its outcome from exports.
func (d Descriptor) DecodeResult(raw json.RawMessage) (Result, error) {
	result := Result{Exports: map[string]json.RawMessage{}}
	if len(raw) > ResultLimit {
		return result, fmt.Errorf("step result exceeds 64 KiB")
	}
	var fields map[string]json.RawMessage
	if err := Decode(raw, &fields); err != nil {
		return result, err
	}
	if err := Decode(fields[FieldOutcome], &result.Outcome); err != nil {
		return result, fmt.Errorf("result outcome: %w", err)
	}
	if !slices.Contains(d.Contract.Outcomes, result.Outcome) {
		return result, fmt.Errorf("unexpected outcome %q", result.Outcome)
	}
	delete(fields, FieldOutcome)
	for key, value := range fields {
		typeOf, ok := d.Contract.Outputs[key]
		if !ok {
			return result, fmt.Errorf("unexpected result field %s", key)
		}
		if err := typeOf.Validate(value); err != nil {
			return result, fmt.Errorf("result field %s: %w", key, err)
		}
		result.Exports[key] = value
	}
	for key := range d.Contract.Outputs {
		if _, ok := fields[key]; !ok {
			return result, fmt.Errorf("missing result field %s", key)
		}
	}
	if d.ValidateResult != nil {
		if err := d.ValidateResult(result); err != nil {
			return result, err
		}
	}
	return result, nil
}
