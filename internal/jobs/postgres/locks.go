package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ember-workbench/briquettes/internal/jobs"
)

const (
	lockReleaseTimeout = 5 * time.Second
	lockRetryDelay     = time.Second
)

// Locks holds session-level advisory locks for provider calls.
type Locks struct{ pool *pgxpool.Pool }

// NewLocks uses the shared pool. The caller owns its lifetime.
func NewLocks(pool *pgxpool.Pool) *Locks { return &Locks{pool: pool} }

// TryLock serializes provider calls across replicas without holding an open SQL
// transaction. A connection loss releases the lock. The persisted send and clone
// markers still prevent reissuing an operation whose result was lost.
func (db *Locks) TryLock(ctx context.Context, id, lane string) (func(), error) {
	conn, err := db.pool.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	args := pgx.StrictNamedArgs{"key": lane + "/" + id}
	var ok bool
	err = conn.QueryRow(ctx, "SELECT pg_try_advisory_lock(hashtextextended(@key,0))", args).Scan(&ok)
	if err != nil {
		_ = conn.Hijack().Close(context.WithoutCancel(ctx))
		return nil, err
	}
	if !ok {
		conn.Release()
		return nil, jobs.RetryAfter(lockRetryDelay)
	}
	return func() {
		release, cancel := context.WithTimeout(context.WithoutCancel(ctx), lockReleaseTimeout)
		defer cancel()
		if _, err := conn.Exec(release, "SELECT pg_advisory_unlock(hashtextextended(@key,0))", args); err != nil {
			_ = conn.Hijack().Close(release)
			return
		}
		conn.Release()
	}, nil
}
