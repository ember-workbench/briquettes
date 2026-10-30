package orchestrator

import (
	"fmt"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

// StepRegistration pairs a step descriptor with its workflow-side executor.
type StepRegistration struct {
	Descriptor steps.Descriptor
	Executor   StepExecutor
}

// Orchestrator interprets frozen graphs using an immutable registry of supplied step executors.
type Orchestrator struct {
	registry  *steps.Registry
	executors map[string]StepExecutor
}

// New validates step registrations and builds the orchestrator's executor registry.
func New(registrations ...StepRegistration) (*Orchestrator, error) {
	descriptors := make([]steps.Descriptor, 0, len(registrations))
	executors := map[string]StepExecutor{}
	for _, r := range registrations {
		if r.Executor == nil {
			return nil, fmt.Errorf("step %s has no executor", r.Descriptor.Operation)
		}
		descriptors = append(descriptors, r.Descriptor)
		executors[r.Descriptor.Key()] = r.Executor
	}
	registry, err := steps.NewRegistry(descriptors...)
	if err != nil {
		return nil, err
	}
	return &Orchestrator{registry: registry, executors: executors}, nil
}
