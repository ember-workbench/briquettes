package pgxtx

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func TestTransactionScope(t *testing.T) {
	ctx := t.Context()
	pool := new(pgxpool.Pool)
	manager := NewManager(pool)
	require.Error(t, manager.Commit(ctx))
	require.Error(t, manager.Rollback(ctx))
	_, err := RequireTx(ctx, pool)
	require.Error(t, err)
	conn, err := Connection(ctx, pool)
	require.NoError(t, err)
	require.Same(t, pool, conn)

	tx := &rollbackProbe{}
	scoped := context.WithValue(ctx, transactionKey{}, scope{pool: pool, tx: tx})
	child, cancel := context.WithCancel(scoped)
	defer cancel()
	conn, err = Connection(child, pool)
	require.NoError(t, err)
	require.Same(t, tx, conn)
	other := new(pgxpool.Pool)
	_, err = Connection(child, other)
	require.Error(t, err)
	_, err = RequireTx(child, other)
	require.Error(t, err)
	_, err = manager.Begin(child)
	require.Error(t, err)
}

type rollbackProbe struct {
	pgx.Tx
	err     error
	bounded bool
}

func (p *rollbackProbe) Rollback(ctx context.Context) error {
	// Capture cancellation at invocation, before the manager releases its timer.
	p.err = ctx.Err()
	_, p.bounded = ctx.Deadline()
	return pgx.ErrTxClosed
}

func TestCanceledScopeRejectsCommitAndAllowsCleanup(t *testing.T) {
	pool := new(pgxpool.Pool)
	manager := NewManager(pool)
	tx := &rollbackProbe{}
	ctx, cancel := context.WithCancel(context.WithValue(t.Context(), transactionKey{}, scope{pool: pool, tx: tx}))
	cancel()
	require.ErrorIs(t, manager.Commit(ctx), context.Canceled)
	require.NoError(t, manager.Rollback(ctx))
	require.NoError(t, tx.err)
	require.True(t, tx.bounded)
}
