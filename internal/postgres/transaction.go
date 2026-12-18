package postgres

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/pgxtx"
)

// Transactions adds Briquettes error classification and work item locking.
type Transactions struct {
	pool    *pgxpool.Pool
	manager *pgxtx.Manager
}

// NewTransactions uses the shared pool. The caller owns its lifetime.
func NewTransactions(pool *pgxpool.Pool) *Transactions {
	return &Transactions{pool: pool, manager: pgxtx.NewManager(pool)}
}

// Begin starts a creation transaction. The caller must defer Rollback.
func (m *Transactions) Begin(ctx context.Context) (context.Context, error) {
	child, err := m.manager.Begin(ctx)
	return child, Classify(err)
}

// BeginWorkItem locks the item before reading admission state. On success
// the caller must defer Rollback and use the returned context until Commit.
func (m *Transactions) BeginWorkItem(ctx context.Context, id workitems.ID) (context.Context, bool, error) {
	ctx, err := m.Begin(ctx)
	if err != nil {
		return nil, false, err
	}
	tx, err := pgxtx.RequireTx(ctx, m.pool)
	if err != nil {
		m.Rollback(ctx)
		return nil, false, Classify(err)
	}
	open, err := lockWorkItem(ctx, tx, id)
	if err != nil {
		m.Rollback(ctx)
		return nil, false, err
	}
	return ctx, open, nil
}

// Commit finishes the caller's transaction and reports persistence failure.
func (m *Transactions) Commit(ctx context.Context) error { return Classify(m.manager.Commit(ctx)) }

// Rollback releases the transaction and logs cleanup failures without
// replacing the error that caused the operation to stop.
func (m *Transactions) Rollback(ctx context.Context) {
	if err := m.manager.Rollback(ctx); err != nil {
		slog.ErrorContext(ctx, "transaction rollback failed", "error", err)
	}
}
