// Package executions owns execution submission and read SQL.
package executions

import (
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ember-workbench/briquettes/internal/events"
)

// Repository executes SQL on a caller-owned pool; it does not close the pool.
type Repository struct{ pool *pgxpool.Pool }

// New binds persistence operations to an existing pool.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

func translate(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return events.ErrNotFound
	}
	return err
}
