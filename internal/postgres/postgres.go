package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const defaultPoolSize = 12

// Connect opens the shared database pool with room for workers and HTTP requests.
// The caller must close the pool after stopping workers.
func Connect(ctx context.Context, url string) (*pgxpool.Pool, error) {
	if err := validateURI(url); err != nil {
		return nil, err
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, errors.New("invalid PostgreSQL connection settings")
	}
	cfg.MaxConns = max(cfg.MaxConns, defaultPoolSize)
	return pgxpool.NewWithConfig(ctx, cfg)
}

// Classify maps repository failures to application errors while preserving cancellation and causes.
func Classify(err error) error {
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return apperr.ErrNotFound
	case err == nil, errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded), errors.Is(err, apperr.ErrInvalid), errors.Is(err, apperr.ErrNotFound), errors.Is(err, apperr.ErrUnavailable):
		return err
	default:
		return fmt.Errorf("%w: %w", apperr.ErrUnavailable, err)
	}
}

// lockWorkItem serializes lifecycle, dispatch and sandbox changes until tx ends.
// Read dependent rows after the lock is granted so a waiting writer sees the
// previous transaction's changes. The result reports whether admission is open.
func lockWorkItem(ctx context.Context, tx pgx.Tx, id workitems.ID) (bool, error) {
	if !id.Valid() {
		return false, apperr.ErrInvalid
	}
	var open bool
	err := tx.QueryRow(ctx, `
		SELECT status IN (@open, @pending) FROM work_items
		WHERE id = @item FOR UPDATE`, pgx.StrictNamedArgs{
		"item": id, "open": workitems.StatusOpen, "pending": workitems.StatusPending,
	}).Scan(&open)
	return open, Classify(err)
}
