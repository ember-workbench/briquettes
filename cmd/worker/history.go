package main

import (
	"context"
	"errors"
	"net/url"
	"os"

	"github.com/ember-workbench/briquettes/internal/capture"
	"github.com/ember-workbench/briquettes/internal/factoryclient"
	"github.com/ember-workbench/briquettes/internal/harness"
	"github.com/ember-workbench/briquettes/internal/history"
)

func captureModel(config harness.Config) history.Model {
	model := history.Model{
		Backend:         config.Backend,
		CLIVersion:      config.CLIVersion,
		SelectionPolicy: history.ModelDefault,
		RequestedModel:  config.Model,
	}
	if model.CLIVersion == "" {
		model.CLIVersion = history.ModelUnknown
	}
	if config.Model != "" {
		model.SelectionPolicy = history.ModelExplicit
	}
	if config.Backend == harness.BackendMock {
		model.CLIVersion = harness.BackendMock
		model.SelectionPolicy = history.ModelUnknown
	}
	if provider, err := url.Parse(config.BaseURL); err == nil && provider.Host != "" {
		model.Provider = provider.Scheme + "://" + provider.Host
	}
	return model
}

type historyRuntime struct {
	box    *capture.Outbox
	cancel context.CancelFunc
	done   chan struct{}
}

func startHistory(ctx context.Context, config *configuration) (*historyRuntime, error) {
	if !config.History.Enabled() {
		return nil, nil
	}
	box, err := capture.OpenOutbox(config.History.Directory, config.History.Capacity)
	if err != nil {
		return nil, err
	}
	client, err := factoryclient.New(config.History.URL, config.History.Token)
	if err != nil {
		return nil, errors.Join(err, box.Close())
	}
	sender, err := capture.NewSender(box, client)
	if err != nil {
		return nil, errors.Join(err, box.Close())
	}
	ctx, cancel := context.WithCancel(ctx)
	runtime := &historyRuntime{box: box, cancel: cancel, done: make(chan struct{})}
	config.Agent.Capture = capture.NewFactory(box, config.Artifacts, config.Model, capture.NewMirror(os.Stdout, os.Stderr))
	go func() { defer close(runtime.done); _ = sender.Run(ctx) }() // Run exits only on owned cancellation.
	return runtime, nil
}

func (r *historyRuntime) Close() error {
	if r == nil {
		return nil
	}
	r.cancel()
	<-r.done
	return r.box.Close()
}
