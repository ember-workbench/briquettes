package worker

import (
	"context"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
)

// Registration binds one named typed activity to the host's identity and lifecycle guards.
type Registration struct {
	Name string
	bind func(definition.WorkerDescriptor, *activityLifecycle) any
}

// Activity preserves the concrete Temporal payload types while adding the host's
// identity guard, logging and cancellation ownership at registration time.
func Activity[I invocationInput, O any](name string, call func(context.Context, I) (O, error)) Registration {
	if call == nil {
		return Registration{Name: name}
	}
	return Registration{Name: name, bind: func(descriptor definition.WorkerDescriptor, lifecycle *activityLifecycle) any {
		return guard(descriptor, lifecycle, call)
	}}
}
