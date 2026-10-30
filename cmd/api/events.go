package main

import (
	"context"
	"log/slog"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ember-workbench/briquettes/internal/api/handlers/rest"
	eventrepo "github.com/ember-workbench/briquettes/internal/api/repositories/events"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/events"
	temporalevents "github.com/ember-workbench/briquettes/internal/events/temporal"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

type eventsRuntime struct {
	transport  *rest.EventsConfig
	repository *eventrepo.Repository
	cancel     context.CancelFunc
	done       chan struct{}
}

func startEvents(ctx context.Context, pool *pgxpool.Pool, store *artifact.Store, provider temporalevents.Provider, namespace string, registry *steps.Registry) (*eventsRuntime, error) {
	if pool == nil {
		return nil, nil
	}
	repository := eventrepo.New(pool)
	ctx, cancel := context.WithCancel(ctx)
	collector, err := temporalevents.NewCollector(provider, repository, store, namespace)
	if err != nil {
		cancel()
		return nil, err
	}
	runtime := &eventsRuntime{
		repository: repository,
		cancel:     cancel,
		done:       make(chan struct{}),
		transport:  &rest.EventsConfig{Ingestor: events.NewIngestor(repository, store), Queries: events.NewQueries(repository)},
	}
	processor := events.NewProcessor(repository, store, map[string]events.Transformer{events.SourceWorker: events.WorkerTransformer{}, events.SourceCodex: events.CodexTransformer{}, events.SourceClaude: events.ClaudeTransformer{}, events.SourceTemporal: temporalevents.NewTransformer(repository, store, registry)})
	var group sync.WaitGroup
	for _, component := range []struct {
		name string
		run  func(context.Context) error
	}{{"processor", processor.Run}, {"collector", collector.Run}} {
		group.Add(1)
		go func() {
			defer group.Done()
			if err := component.run(ctx); err != nil && ctx.Err() == nil {
				slog.ErrorContext(ctx, "history component stopped", "component", component.name, "error", err)
			}
		}()
	}
	go func() { group.Wait(); close(runtime.done) }()
	return runtime, nil
}

// Close cancels and joins API event collection/processing before the caller closes shared resources.
func (r *eventsRuntime) Close() {
	r.cancel()
	<-r.done
}
