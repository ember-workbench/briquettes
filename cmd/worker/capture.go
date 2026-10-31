package main

import (
	"context"
	"errors"
	"os"

	"github.com/ember-workbench/briquettes/internal/capture"
	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/harness"
)

func captureModel(backend string) events.Model {
	model := events.Model{
		Backend:         backend,
		CLIVersion:      events.ModelUnknown,
		SelectionPolicy: events.ModelUnknown,
	}
	if backend == harness.BackendMock {
		model.CLIVersion = harness.BackendMock
		model.SelectionPolicy = events.ModelUnknown
	}
	return model
}

type captureRuntime struct {
	box    *capture.Outbox
	cancel context.CancelFunc
	done   chan struct{}
}

func startCapture(ctx context.Context, config *configuration) (*captureRuntime, error) {
	if !config.History.Enabled() {
		return nil, nil
	}
	box, err := capture.OpenExecutionOutbox(config.Workspaces.Root(), config.Descriptor.WorkspaceGroup, config.History.Directory, config.History.Capacity)
	if err != nil {
		return nil, err
	}
	sender, err := capture.NewSender(box, config.Publisher)
	if err != nil {
		return nil, errors.Join(err, box.Close())
	}
	ctx, cancel := context.WithCancel(ctx)
	runtime := &captureRuntime{box: box, cancel: cancel, done: make(chan struct{})}
	config.Agent.Capture = capture.NewFactory(box, config.Model, map[string]string{
		harness.BackendCodex:  os.Getenv(harness.EnvCodexVersion),
		harness.BackendClaude: os.Getenv(harness.EnvClaudeVersion),
	})
	go func() { defer close(runtime.done); _ = sender.Run(ctx) }() // Run exits only on owned cancellation.
	return runtime, nil
}

// Close stops capture delivery and closes its outbox after admitted activities have stopped.
func (r *captureRuntime) Close() error {
	if r == nil {
		return nil
	}
	r.cancel()
	<-r.done
	return r.box.Close()
}

// Refresh reloads transferred originals once before a business activity starts.
// Delivery still belongs to the existing worker-wide Sender.
func (r *captureRuntime) Refresh(ctx context.Context) error {
	if r == nil {
		return nil
	}
	return r.box.Refresh(ctx)
}
