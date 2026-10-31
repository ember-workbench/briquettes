// Package worker hosts supplied Temporal activities and owns their admission,
// cancellation and cleanup before process dependencies are closed.
package worker

import (
	"context"
	"fmt"
	"sync"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	temporalworker "go.temporal.io/sdk/worker"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
)

// Business activity concurrency is independent of native session admission.
const (
	privateWorkspaceConcurrency = 1
	// One per-step session owns this worker until manager collection and cleanup finish.
	privateWorkspaceSessionConcurrency = 1
)

type backend interface {
	Start() error
	Stop()
	RegisterActivityWithOptions(any, activity.RegisterOptions)
}

// Host owns Temporal polling and the admission, cancellation and joining of activities.
type Host struct {
	backend          backend
	activities       *activityLifecycle
	mu               sync.Mutex
	started, stopped bool
	stopOnce         sync.Once
}

// New constructs a host for the advertised queue and supplied typed activity registrations.
func New(connection client.Client, descriptor definition.WorkerDescriptor, registrations ...Registration) (*Host, error) {
	if descriptor.Queue == "" {
		return nil, fmt.Errorf("worker queue is required")
	}
	sdk := temporalworker.New(connection, descriptor.Queue, temporalworker.Options{
		MaxConcurrentActivityExecutionSize: privateWorkspaceConcurrency,
		EnableSessionWorker:                descriptor.WorkspaceGroup != "",
		MaxConcurrentSessionExecutionSize:  privateWorkspaceSessionConcurrency,
	})
	return newHost(sdk, descriptor, registrations...)
}
func newHost(sdk backend, descriptor definition.WorkerDescriptor, registrations ...Registration) (*Host, error) {
	names := map[string]bool{}
	for _, registration := range registrations {
		if registration.Name == "" || registration.bind == nil {
			return nil, fmt.Errorf("activity name and implementation are required")
		}
		if names[registration.Name] {
			return nil, fmt.Errorf("duplicate activity %q", registration.Name)
		}
		names[registration.Name] = true
	}
	host := &Host{backend: sdk, activities: newActivityLifecycle()}
	for _, registration := range registrations {
		sdk.RegisterActivityWithOptions(registration.bind(descriptor, host.activities), activity.RegisterOptions{Name: registration.Name})
	}
	return host, nil
}

// SetActivityInitializer installs local restored-state loading before polling starts.
func (h *Host) SetActivityInitializer(initialize func(context.Context) error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.started || h.stopped {
		return fmt.Errorf("activity initializer must be set before start")
	}
	h.activities.initialize = initialize
	return nil
}

// Start begins polling once; a failed start cancels and joins any admitted calls.
func (h *Host) Start() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stopped {
		return context.Canceled
	}
	if h.started {
		return fmt.Errorf("worker host already started")
	}
	if err := h.backend.Start(); err != nil {
		h.stopped = true
		h.activities.stop()
		h.activities.active.Wait()
		return err
	}
	h.started = true
	return nil
}

// Stop rejects new calls, cancels admitted work, stops polling, then joins cleanup.
func (h *Host) Stop() {
	h.stopOnce.Do(func() {
		h.mu.Lock()
		h.stopped = true
		started := h.started
		h.activities.stop()
		h.mu.Unlock()
		if started {
			h.backend.Stop()
		}
		h.activities.active.Wait()
	})
}
