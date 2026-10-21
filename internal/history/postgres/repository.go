// Package postgres owns history SQL, transactions, and durable publication order.
package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ember-workbench/briquettes/internal/history"
)

type Repository struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

func (r *Repository) CheckSchema(ctx context.Context) error {
	var version int
	var dirty bool
	if err := r.pool.QueryRow(ctx, "SELECT version,dirty FROM schema_migrations").Scan(&version, &dirty); err != nil {
		return fmt.Errorf("history schema missing; run migrate: %w", err)
	}
	if version != history.SchemaVersion || dirty {
		return fmt.Errorf("history schema incompatible: version %d, dirty %t; expected %d", version, dirty, history.SchemaVersion)
	}
	return nil
}

func nextCursor(ctx context.Context, tx pgx.Tx) (int64, error) {
	var cursor int64
	err := tx.QueryRow(ctx, "UPDATE history_publication SET value=value+1 WHERE singleton RETURNING value").Scan(&cursor)
	return cursor, err
}

func translate(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return history.ErrNotFound
	}
	return err
}

func encode(value any) ([]byte, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode history persistence value: %w", err)
	}
	return data, nil
}

func recordFrom(envelope, body []byte) (history.Record, error) {
	var record history.Record
	if err := json.Unmarshal(envelope, &record); err != nil {
		return record, fmt.Errorf("decode stored source record: %w", err)
	}
	if record.Body.Artifact == nil {
		if body == nil {
			body = []byte{}
		}
		record.Body.Inline = &body
	}
	return record, nil
}
