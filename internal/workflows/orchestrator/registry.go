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
	registry     *steps.Registry
	executors    map[string]StepExecutor
	managerQueue string
}

// New validates step registrations and builds the orchestrator's executor registry.
func New(managerQueue string, registrations ...StepRegistration) (*Orchestrator, error) {
	if managerQueue == "" {
		return nil, fmt.Errorf("workspace manager queue is required")
	}
	descriptors := make([]steps.Descriptor, 0, len(registrations))
	executors := map[string]StepExecutor{}
	for _, r := range registrations {
		if r.Executor == nil {
			return nil, fmt.Errorf("step %s has no executor", r.Descriptor.Type)
		}
		descriptors = append(descriptors, r.Descriptor)
		executors[r.Descriptor.Type] = r.Executor
	}
	registry, err := steps.NewRegistry(descriptors...)
	if err != nil {
		return nil, err
	}
	return &Orchestrator{registry: registry, executors: executors, managerQueue: managerQueue}, nil
}
