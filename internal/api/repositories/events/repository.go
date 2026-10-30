// Package events owns event persistence and atomic publication SQL.
package events

import (
	"encoding/json"
	"errors"
	"fmt"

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

func encode(value any) ([]byte, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode history persistence value: %w", err)
	}
	return data, nil
}

func recordFrom(envelope, body []byte) (events.Record, error) {
	var record events.Record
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
