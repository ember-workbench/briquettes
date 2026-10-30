package steps

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

// Registry is immutable after construction. Resolution returns copies of public
// metadata so a caller cannot mutate the catalog seen by another execution.
type Registry struct{ descriptors []Descriptor }

// Key returns the operation and literal selectors that identify this descriptor.
func (d Descriptor) Key() string {
	selection, _ := json.Marshal(d.Select)
	return d.Operation + ":" + string(selection)
}

// NewRegistry rejects incomplete or overlapping descriptors and copies their metadata.
func NewRegistry(descriptors ...Descriptor) (*Registry, error) {
	r := &Registry{}
	for _, d := range descriptors {
		if d.Operation == "" || len(d.Contract.Outcomes) == 0 {
			return nil, fmt.Errorf("step registration needs operation and outcomes")
		}
		for _, existing := range r.descriptors {
			if existing.Operation != d.Operation {
				continue
			}
			overlap := true
			for name, value := range existing.Select {
				if other, ok := d.Select[name]; ok && other != value {
					overlap = false
				}
			}
			if overlap {
				return nil, fmt.Errorf("duplicate or overlapping step registration %s", d.Operation)
			}
		}
		r.descriptors = append(r.descriptors, cloneDescriptor(d))
	}
	return r, nil
}

// Resolve selects exactly one descriptor for the operation and literal bindings.
func (r *Registry) Resolve(operation string, bindings map[string]Binding) (Descriptor, error) {
	if r == nil {
		return Descriptor{}, fmt.Errorf("step registry is not configured")
	}
	for _, d := range r.descriptors {
		if d.Operation != operation {
			continue
		}
		matches := true
		for name, want := range d.Select {
			var value string
			b, ok := bindings[name]
			if !ok || b.From != "" || json.Unmarshal(b.Value, &value) != nil || value != want {
				matches = false
				break
			}
		}
		if matches {
			return cloneDescriptor(d), nil
		}
	}
	return Descriptor{}, fmt.Errorf("unknown step selection %q", operation)
}

// Supports reports whether the registry contains the advertised operation.
func (r *Registry) Supports(operation string) bool {
	if r == nil {
		return false
	}
	return slices.ContainsFunc(r.descriptors, func(d Descriptor) bool { return d.Operation == operation })
}

// Requirements combines the capabilities of an advertised operation's variants.
func (r *Registry) Requirements(operation string) (workspace, agentSettings, known bool) {
	if r == nil {
		return
	}
	for _, d := range r.descriptors {
		if d.Operation == operation {
			known = true
			workspace = workspace || d.Contract.RequiresWorkspace
			agentSettings = agentSettings || d.Contract.AcceptsAgentSettings
		}
	}
	return
}

func cloneDescriptor(d Descriptor) Descriptor {
	d.Phases = slices.Clone(d.Phases)
	d.Select = maps.Clone(d.Select)
	d.Contract.Inputs = maps.Clone(d.Contract.Inputs)
	d.Contract.Outputs = maps.Clone(d.Contract.Outputs)
	d.Contract.Outcomes = slices.Clone(d.Contract.Outcomes)
	return d
}
