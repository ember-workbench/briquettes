package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ember-workbench/briquettes/internal/api"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/history/postgres"
	"github.com/ember-workbench/briquettes/internal/schedulerhistory"
)

const historyStartupTimeout = 10 * time.Second

type historySettings struct{ databaseURL, ingestToken string }

func loadHistorySettings() (historySettings, error) {
	settings := historySettings{databaseURL: os.Getenv(history.EnvDatabaseURL), ingestToken: os.Getenv(history.EnvIngestToken)}
	if settings.databaseURL == "" && settings.ingestToken != "" {
		return settings, fmt.Errorf("%s is required when history is configured", history.EnvDatabaseURL)
	}
	if settings.databaseURL != "" && settings.ingestToken == "" {
		return settings, fmt.Errorf("%s is required when history is configured", history.EnvIngestToken)
	}
	return settings, nil
}

type historyRuntime struct {
	transport  *api.HistoryConfig
	repository *postgres.Repository
	pool       *pgxpool.Pool
	cancel     context.CancelFunc
	done       chan struct{}
}

func startHistory(ctx context.Context, settings historySettings, store *artifact.Store, provider schedulerhistory.Provider, namespace string) (*historyRuntime, error) {
	if settings.databaseURL == "" {
		return nil, nil
	}
	startupCtx, cancelStartup := context.WithTimeout(ctx, historyStartupTimeout)
	defer cancelStartup()
	pool, err := pgxpool.New(startupCtx, settings.databaseURL)
	if err != nil {
		return nil, fmt.Errorf("configure history database: %w", err)
	}
	repository := postgres.New(pool)
	if err := repository.CheckSchema(startupCtx); err != nil {
		pool.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	collector, err := schedulerhistory.NewCollector(provider, repository, store, namespace)
	if err != nil {
		cancel()
		pool.Close()
		return nil, err
	}
	runtime := &historyRuntime{
		pool:       pool,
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
	r.pool.Close()
}
