// Package pgxtx carries a pgx transaction in a context for sequential use
// across repositories sharing one pool. The caller owns transaction lifetime.
package pgxtx

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const rollbackTimeout = 5 * time.Second

type transactionKey struct{}
type scope struct {
	pool *pgxpool.Pool
	tx   pgx.Tx
}

// Manager starts and finishes transactions on a caller-owned pool.
type Manager struct{ pool *pgxpool.Pool }

// NewManager binds transaction operations to pool without taking ownership.
func NewManager(pool *pgxpool.Pool) *Manager { return &Manager{pool: pool} }

// Begin returns a transaction context. Defer Rollback immediately, then
// Commit on success. Nested transactions are rejected. Use the parent
// context for subsequent work once the transaction ends.
func (m *Manager) Begin(ctx context.Context) (context.Context, error) {
	if ctx.Value(transactionKey{}) != nil {
		return nil, errors.New("nested transaction")
	}
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return context.WithValue(ctx, transactionKey{}, scope{pool: m.pool, tx: tx}), nil
}

// Commit commits the transaction associated with ctx unless already canceled.
func (m *Manager) Commit(ctx context.Context) error {
	tx, err := RequireTx(ctx, m.pool)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Rollback releases an uncommitted transaction even after cancellation.
// It is safe to defer after Begin and does nothing after Commit.
func (m *Manager) Rollback(ctx context.Context) error {
	tx, err := RequireTx(ctx, m.pool)
	if err != nil {
		return err
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), rollbackTimeout)
	defer cancel()
	err = tx.Rollback(cleanup)
	if errors.Is(err, pgx.ErrTxClosed) {
		return nil
	}
	return err
}

// RequireTx refuses to run atomic writes outside the owning pool's transaction.
func RequireTx(ctx context.Context, pool *pgxpool.Pool) (pgx.Tx, error) {
	s, ok := ctx.Value(transactionKey{}).(scope)
	if !ok || s.pool != pool {
		return nil, errors.New("missing transaction for PostgreSQL pool")
	}
	return s.tx, nil
}

// Executor supports reads and standalone writes on a pool or transaction.
type Executor interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// Connection joins the current transaction when present. Operations requiring
// atomicity with other writes must use RequireTx instead.
func Connection(ctx context.Context, pool *pgxpool.Pool) (Executor, error) {
	if ctx.Value(transactionKey{}) == nil {
		return pool, nil
	}
	return RequireTx(ctx, pool)
}
