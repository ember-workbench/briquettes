package main

import (
	"context"
	"log/slog"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ember-workbench/briquettes/internal/api"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/history/postgres"
	"github.com/ember-workbench/briquettes/internal/schedulerhistory"
)

type historySettings struct{ ingestToken string }

type historyRuntime struct {
	transport  *api.HistoryConfig
	repository *postgres.Repository
	cancel     context.CancelFunc
	done       chan struct{}
}

func startHistory(ctx context.Context, pool *pgxpool.Pool, settings historySettings, store *artifact.Store, provider schedulerhistory.Provider, namespace string) (*historyRuntime, error) {
	if pool == nil || settings.ingestToken == "" {
		return nil, nil
	}
	repository := postgres.New(pool)
	ctx, cancel := context.WithCancel(ctx)
	collector, err := schedulerhistory.NewCollector(provider, repository, store, namespace)
	if err != nil {
		cancel()
		return nil, err
	}
	runtime := &historyRuntime{
		repository: repository,
		cancel:     cancel,
		done:       make(chan struct{}),
		transport:  &api.HistoryConfig{Ingestor: history.NewIngestor(repository, store), Queries: history.NewQueries(repository), IngestToken: settings.ingestToken},
	}
	processor := history.NewProcessor(repository, store, map[string]history.Transformer{history.SourceWorker: history.WorkerTransformer{}, history.SourceCodex: history.CodexTransformer{}, history.SourceScheduler: schedulerhistory.NewTransformer(repository, store)})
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

func (r *historyRuntime) Close() {
	r.cancel()
	<-r.done
}
