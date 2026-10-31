package steps

import (
	"fmt"
	"maps"
	"slices"
)

// Registry is immutable after construction. Resolution returns copies of public
// metadata so a caller cannot mutate the catalog seen by another execution.
type Registry struct{ descriptors []Descriptor }

// NewRegistry rejects incomplete or duplicate step types and copies their metadata.
func NewRegistry(descriptors ...Descriptor) (*Registry, error) {
	r := &Registry{}
	for _, d := range descriptors {
		if d.Type == "" || len(d.Contract.Outcomes) == 0 {
			return nil, fmt.Errorf("step registration needs type and outcomes")
		}
		for _, existing := range r.descriptors {
			if existing.Type != d.Type {
				continue
			}
			return nil, fmt.Errorf("duplicate step registration %s", d.Type)
		}
		r.descriptors = append(r.descriptors, cloneDescriptor(d))
	}
	return r, nil
}

// Resolve returns the contract owned by an explicit step type.
func (r *Registry) Resolve(stepType string) (Descriptor, error) {
	if r == nil {
		return Descriptor{}, fmt.Errorf("step registry is not configured")
	}
	for _, d := range r.descriptors {
		if d.Type != stepType {
			continue
		}
		return cloneDescriptor(d), nil
	}
	return Descriptor{}, fmt.Errorf("unknown step type %q", stepType)
}

// Supports reports whether the registry contains the advertised step type.
func (r *Registry) Supports(stepType string) bool {
	if r == nil {
		return false
	}
	return slices.ContainsFunc(r.descriptors, func(d Descriptor) bool { return d.Type == stepType })
}

// Requirements returns the capabilities of an advertised step type.
func (r *Registry) Requirements(stepType string) (workspace, agentSettings, known bool) {
	if r == nil {
		return
	}
	for _, d := range r.descriptors {
		if d.Type == stepType {
			known = true
			workspace = workspace || d.Contract.RequiresWorkspace
			agentSettings = agentSettings || d.Contract.AcceptsAgentSettings
		}
	}
	return
}

func cloneDescriptor(d Descriptor) Descriptor {
	d.Phases = slices.Clone(d.Phases)
	d.Contract.Inputs = maps.Clone(d.Contract.Inputs)
	d.Contract.Outputs = maps.Clone(d.Contract.Outputs)
	d.Contract.Outcomes = slices.Clone(d.Contract.Outcomes)
	return d
}
