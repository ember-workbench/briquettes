package steps

import (
	"encoding/json"
	"testing"
)

func TestRegistryRejectsDuplicateSelection(t *testing.T) {
	d := Descriptor{Operation: "custom", Contract: Contract{Outcomes: []string{"ready"}}}
	if _, err := NewRegistry(d, d); err == nil {
		t.Fatal("duplicate registration accepted")
	}
}

func TestUnknownStep(t *testing.T) {
	r, err := NewRegistry(Descriptor{Operation: "custom", Contract: Contract{Outcomes: []string{"ready"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Resolve("unknown", nil); err == nil {
		t.Fatal("unknown operation accepted")
	}
}

func TestInputPresenceAndShape(t *testing.T) {
	d := Descriptor{Operation: "custom", Contract: Contract{Inputs: map[string]Field{"text": {Type: String}}, Outputs: map[string]ValueType{"answer": String}, Outcomes: []string{"ready"}}, Input: func(_ Invocation, values map[string]json.RawMessage) (any, error) {
		var text string
		err := json.Unmarshal(values["text"], &text)
		return text, err
	}}
	for _, fields := range []map[string]json.RawMessage{nil, {"text": json.RawMessage(`null`)}, {"text": json.RawMessage(`1`)}, {"text": json.RawMessage(`"ok" true`)}, {"text": json.RawMessage(`"ok"`), "unknown": json.RawMessage(`true`)}} {
		if _, err := d.DecodeInput(Invocation{}, fields); err == nil {
			t.Fatalf("invalid input accepted: %v", fields)
		}
	}
	input, err := d.DecodeInput(Invocation{}, map[string]json.RawMessage{"text": json.RawMessage(`"ok"`)})
	if err != nil || input != "ok" {
		t.Fatalf("input = %v, %v", input, err)
	}
	result, err := d.DecodeResult(json.RawMessage(`{"outcome":"ready","answer":"yes"}`))
	if err != nil || result.Outcome != "ready" || string(result.Exports["answer"]) != `"yes"` {
		t.Fatalf("result = %v, %v", result, err)
	}
	if _, err = d.DecodeResult(json.RawMessage(`{"outcome":"ready","answer":"yes","extra":true}`)); err == nil {
		t.Fatal("unknown output accepted")
	}
}

func TestSelectorChoosesOwner(t *testing.T) {
	a := Descriptor{Operation: "custom", Select: map[string]string{"format": "a"}, Contract: Contract{Outcomes: []string{"a"}}}
	b := Descriptor{Operation: "custom", Select: map[string]string{"format": "b"}, Contract: Contract{Outcomes: []string{"b"}}}
	r, err := NewRegistry(a, b)
	if err != nil {
		t.Fatal(err)
	}
	d, err := r.Resolve("custom", map[string]Binding{"format": {Value: json.RawMessage(`"b"`)}})
	if err != nil || d.Contract.Outcomes[0] != "b" {
		t.Fatalf("selection = %v, %v", d, err)
	}
	if _, err = r.Resolve("custom", nil); err == nil {
		t.Fatal("missing selector accepted")
	}
}
