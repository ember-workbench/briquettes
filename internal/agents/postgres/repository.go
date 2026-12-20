// Package postgres persists the shared Agent catalogue.
package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ember-workbench/briquettes/internal/agents"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/pkg/pgxtx"
)

// Repository writes catalogue observations in the caller's transaction.
type Repository struct{ pool *pgxpool.Pool }

// NewRepository borrows the shared database pool.
func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool} }

const archiveHarness = `
UPDATE harnesses
SET archived_at = now()
WHERE namespace = @namespace
  AND archived_at IS NULL
  AND name = @name
  AND id IS DISTINCT FROM @id::uuid
`

const upsertHarness = `
INSERT INTO harnesses (
    id,
    namespace,
    name,
    runtime,
    workload_image,
    conditions
) VALUES (
    @id,
    @namespace,
    @name,
    @runtime,
    @image,
    '[]'::jsonb
)
ON CONFLICT (id) DO UPDATE
SET
    runtime = excluded.runtime,
    workload_image = excluded.workload_image,
    last_seen_at = now(),
    archived_at = NULL
WHERE harnesses.namespace = excluded.namespace
  AND harnesses.name = excluded.name
  AND (
      harnesses.archived_at IS NOT NULL
      OR harnesses.runtime IS DISTINCT FROM excluded.runtime
      OR harnesses.workload_image IS DISTINCT FROM excluded.workload_image
  )
`

const archiveAgent = `
UPDATE agents
SET archived_at = now()
WHERE namespace = @namespace
  AND archived_at IS NULL
  AND name = @name
  AND id IS DISTINCT FROM @id::uuid
`

const upsertAgent = `
INSERT INTO agents (
    id,
    namespace,
    name,
    harness_name,
    harness_id,
    observed_generation,
    desired_revision,
    latest_successful_revision,
    workload_image,
    warnings,
    conditions
) VALUES (
    @id,
    @namespace,
    @name,
    @harness,
    (
        SELECT id
        FROM harnesses
        WHERE namespace = @namespace
          AND name = @harness
          AND archived_at IS NULL
    ),
    @generation,
    @desired,
    @successful,
    @image,
    COALESCE(@warnings::text[], '{}'),
    @conditions
)
ON CONFLICT (id) DO UPDATE
SET
    harness_name = excluded.harness_name,
    harness_id = excluded.harness_id,
    observed_generation = excluded.observed_generation,
    desired_revision = excluded.desired_revision,
    latest_successful_revision = excluded.latest_successful_revision,
    workload_image = excluded.workload_image,
    warnings = excluded.warnings,
    conditions = excluded.conditions,
    last_seen_at = now(),
    archived_at = NULL
WHERE agents.namespace = excluded.namespace
  AND agents.name = excluded.name
  AND (
      agents.archived_at IS NOT NULL
      OR agents.harness_name IS DISTINCT FROM excluded.harness_name
      OR agents.harness_id IS DISTINCT FROM excluded.harness_id
      OR agents.observed_generation IS DISTINCT FROM excluded.observed_generation
      OR agents.desired_revision IS DISTINCT FROM excluded.desired_revision
      OR agents.latest_successful_revision IS DISTINCT FROM excluded.latest_successful_revision
      OR agents.workload_image IS DISTINCT FROM excluded.workload_image
      OR agents.warnings IS DISTINCT FROM excluded.warnings
      OR agents.conditions IS DISTINCT FROM excluded.conditions
  )
`

// Active returns the keys to recheck for deletions missed while offline.
func (db *Repository) Active(ctx context.Context, namespace string) ([]agents.Key, error) {
	rows, err := db.pool.Query(ctx, `
SELECT
    @agent::text,
    name
FROM agents
WHERE namespace = @namespace
  AND archived_at IS NULL
UNION ALL
SELECT
    @harness::text,
    name
FROM harnesses
WHERE namespace = @namespace
  AND archived_at IS NULL
`, pgx.StrictNamedArgs{
		"agent":     agents.AgentKind,
		"harness":   agents.HarnessKind,
		"namespace": namespace,
	})
	if err != nil {
		return nil, postgres.Classify(err)
	}
	keys, err := pgx.CollectRows(rows, pgx.RowToStructByPos[agents.Key])
	return keys, postgres.Classify(err)
}

// SaveAgent archives any previous occupant before resolving the current Harness.
func (db *Repository) SaveAgent(ctx context.Context, namespace, name string, a *agents.Agent) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	var id *uuid.UUID
	if a != nil {
		id = (*uuid.UUID)(&a.ID)
	}
	_, err = tx.Exec(ctx, archiveAgent, pgx.StrictNamedArgs{
		"namespace": namespace,
		"name":      name,
		"id":        id,
	})
	if err != nil || a == nil {
		return postgres.Classify(err)
	}
	_, err = tx.Exec(ctx, upsertAgent, pgx.StrictNamedArgs{
		"id":         id,
		"namespace":  namespace,
		"name":       name,
		"harness":    a.HarnessName,
		"generation": a.ObservedGeneration,
		"desired":    a.DesiredRevision,
		"successful": a.LatestSuccessfulRevision,
		"image":      a.WorkloadImage,
		"warnings":   a.Warnings,
		"conditions": conditions(a.Conditions),
	})
	return postgres.Classify(err)
}

// SaveHarness relinks only active Agents that declare this Harness name.
// The controller serializes these transactions with Agent changes.
func (db *Repository) SaveHarness(ctx context.Context, namespace, name string, h *agents.Harness) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	var id *uuid.UUID
	if h != nil {
		id = &h.ID
	}
	key := pgx.StrictNamedArgs{
		"namespace": namespace,
		"name":      name,
		"id":        id,
	}
	if _, err = tx.Exec(ctx, archiveHarness, key); err != nil {
		return postgres.Classify(err)
	}
	if h != nil {
		_, err = tx.Exec(ctx, upsertHarness, pgx.StrictNamedArgs{
			"id":        id,
			"namespace": namespace,
			"name":      name,
			"runtime":   h.Runtime,
			"image":     h.WorkloadImage,
		})
		if err != nil {
			return postgres.Classify(err)
		}
	}
	_, err = tx.Exec(ctx, `
UPDATE agents
SET harness_id = @id
WHERE namespace = @namespace
  AND harness_name = @name
  AND archived_at IS NULL
  AND harness_id IS DISTINCT FROM @id::uuid
`, key)
	return postgres.Classify(err)
}

func conditions(values []agents.Condition) []map[string]any {
	rows := make([]map[string]any, 0, len(values))
	for _, c := range values {
		rows = append(rows, map[string]any{
			"type":               c.Type,
			"status":             c.Status,
			"reason":             c.Reason,
			"message":            c.Message,
			"observedGeneration": c.ObservedGeneration,
			"lastTransitionTime": c.LastTransitionTime,
		})
	}
	return rows
}
