// Package postgres runs durable jobs through River and serializes provider calls.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/ember-workbench/briquettes/internal/jobs"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/pkg/pgxtx"
)

const (
	workerCount            = 4
	repositorySyncInterval = time.Hour
)

// Handlers binds each durable operation to the service responsible for it.
type Handlers struct {
	SyncRepositories           func(context.Context) error
	ProcessExpertResponseEvent func(context.Context, jobs.ProcessExpertResponseEvent) error
	Dispatch                   func(context.Context, jobs.Dispatch) error
	NotifyForeman              func(context.Context, jobs.NotifyForeman, time.Time) error
	PrepareSandbox             func(context.Context, string, time.Time) error
	DeleteSandbox              func(context.Context, string) error
	CancelConversations        func(context.Context, string) error
	StartForeman               func(context.Context, string, bool) error
}

// Queue runs workers and inserts jobs on the caller's transaction.
type Queue struct {
	pool   *pgxpool.Pool
	client *river.Client[pgx.Tx]
}

// NewQueue shares the caller's pool. Configure the handlers after injection.
func NewQueue(pool *pgxpool.Pool) *Queue { return &Queue{pool: pool} }

// Configure binds workers after the services receive their shared queue.
// Call once before starting workers or accepting requests.
func (q *Queue) Configure(app Handlers, timeout time.Duration) error {
	if q.client != nil {
		return fmt.Errorf("job queue already configured")
	}
	if app.ProcessExpertResponseEvent == nil || app.Dispatch == nil || app.NotifyForeman == nil || app.PrepareSandbox == nil || app.DeleteSandbox == nil || app.CancelConversations == nil {
		return fmt.Errorf("all job handlers are required")
	}
	if q.pool.Config().MaxConns <= workerCount {
		return fmt.Errorf("work-item workers require more than %d pool connections", workerCount)
	}
	var periodic []*river.PeriodicJob
	if app.SyncRepositories != nil {
		periodic = append(periodic, river.NewPeriodicJob(river.PeriodicInterval(repositorySyncInterval),
			func() (river.JobArgs, *river.InsertOpts) { return jobs.SyncRepositories{}, nil },
			&river.PeriodicJobOpts{RunOnStart: true}))
	}
	queue, err := river.NewClient(riverpgxv5.New(q.pool), &river.Config{
		Workers:      workers(app),
		PeriodicJobs: periodic,
		Queues:       map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: workerCount}},
		JobTimeout:   timeout,
	})
	if err != nil {
		return err
	}
	q.client = queue
	return nil
}

// Insert schedules a job only if tx commits.
func (q *Queue) Insert(ctx context.Context, args jobs.Args) error {
	tx, err := pgxtx.RequireTx(ctx, q.pool)
	if err != nil {
		return err
	}
	_, err = q.client.InsertTx(ctx, tx, args, nil)
	return postgres.Classify(err)
}

// Start begins processing until shutdown or cancellation.
func (q *Queue) Start(ctx context.Context) error { return q.client.Start(ctx) }

func workers(app Handlers) *river.Workers {
	w := river.NewWorkers()
	if app.SyncRepositories != nil {
		river.AddWorker(w, river.WorkFunc(func(ctx context.Context, _ *river.Job[jobs.SyncRepositories]) error {
			return workerResult(app.SyncRepositories(ctx))
		}))
	}
	if app.StartForeman != nil {
		river.AddWorker(w, river.WorkFunc(func(ctx context.Context, j *river.Job[jobs.StartForeman]) error {
			return workerResult(app.StartForeman(ctx, j.Args.ItemID, j.Attempt >= j.MaxAttempts))
		}))
	}
	river.AddWorker(w, river.WorkFunc(func(ctx context.Context, j *river.Job[jobs.Dispatch]) error {
		return workerResult(app.Dispatch(ctx, j.Args))
	}))
	river.AddWorker(w, river.WorkFunc(func(ctx context.Context, j *river.Job[jobs.ProcessExpertResponseEvent]) error {
		return workerResult(app.ProcessExpertResponseEvent(ctx, j.Args))
	}))
	river.AddWorker(w, river.WorkFunc(func(ctx context.Context, j *river.Job[jobs.NotifyForeman]) error {
		return workerResult(app.NotifyForeman(ctx, j.Args, j.CreatedAt))
	}))
	river.AddWorker(w, river.WorkFunc(func(ctx context.Context, j *river.Job[jobs.PrepareSandbox]) error {
		return workerResult(app.PrepareSandbox(ctx, j.Args.ItemID, j.CreatedAt))
	}))
	river.AddWorker(w, river.WorkFunc(func(ctx context.Context, j *river.Job[jobs.DeleteSandbox]) error {
		return workerResult(app.DeleteSandbox(ctx, j.Args.ItemID))
	}))
	river.AddWorker(w, river.WorkFunc(func(ctx context.Context, j *river.Job[jobs.CancelConversations]) error {
		return workerResult(app.CancelConversations(ctx, j.Args.ItemID))
	}))
	return w
}

func workerResult(err error) error {
	var delay jobs.RetryAfter
	if errors.As(err, &delay) {
		return river.JobSnooze(time.Duration(delay))
	}
	return err
}

// Stop drains workers, interrupting remaining jobs if the shutdown deadline expires.
func (q *Queue) Stop(ctx context.Context) error {
	if err := q.client.Stop(ctx); err != nil {
		return q.client.StopAndCancel(context.WithoutCancel(ctx))
	}
	return nil
}
