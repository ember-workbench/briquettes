package main

import (
	"context"
	"errors"
	"net/url"

	"github.com/ember-workbench/briquettes/internal/capture"
	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/harness"
)

func captureModel(config harness.Config) events.Model {
	model := events.Model{
		Backend:         config.Backend,
		CLIVersion:      config.CLIVersion,
		SelectionPolicy: events.ModelDefault,
		RequestedModel:  config.Model,
	}
	if model.CLIVersion == "" {
		model.CLIVersion = events.ModelUnknown
	}
	if config.Model != "" {
		model.SelectionPolicy = events.ModelExplicit
	}
	if config.Backend == harness.BackendMock {
		model.CLIVersion = harness.BackendMock
		model.SelectionPolicy = events.ModelUnknown
	}
	if provider, err := url.Parse(config.BaseURL); err == nil && provider.Host != "" {
		model.Provider = provider.Scheme + "://" + provider.Host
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
	box, err := capture.OpenOutbox(config.History.Directory, config.History.Capacity)
	if err != nil {
		return nil, err
	}
	sender, err := capture.NewSender(box, config.Publisher)
	if err != nil {
		return nil, errors.Join(err, box.Close())
	}
	ctx, cancel := context.WithCancel(ctx)
	runtime := &captureRuntime{box: box, cancel: cancel, done: make(chan struct{})}
	config.Agent.Capture = capture.NewFactory(box, config.Model)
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
