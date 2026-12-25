// Package postgres persists the shared Agent catalogue.
package postgres

import (
	"context"
	"maps"
	"slices"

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
    agent_template_name,
    agent_template_id,
    harness_id,
    generation,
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
    NULLIF(@template, ''),
    (
        SELECT id
        FROM agent_templates
        WHERE namespace = @namespace
          AND name = @template
          AND archived_at IS NULL
    ),
    (
        SELECT id
        FROM harnesses
        WHERE namespace = @namespace
          AND name = @harness
          AND archived_at IS NULL
    ),
    @generation,
    @observed_generation,
    @desired,
    @successful,
    @image,
    COALESCE(@warnings::text[], '{}'),
    @conditions
)
ON CONFLICT (id) DO UPDATE
SET
    harness_name = excluded.harness_name,
    agent_template_name = excluded.agent_template_name,
    agent_template_id = excluded.agent_template_id,
    harness_id = excluded.harness_id,
    generation = excluded.generation,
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
      OR agents.agent_template_name IS DISTINCT FROM excluded.agent_template_name
      OR agents.agent_template_id IS DISTINCT FROM excluded.agent_template_id
      OR agents.harness_id IS DISTINCT FROM excluded.harness_id
      OR agents.generation IS DISTINCT FROM excluded.generation
      OR agents.observed_generation IS DISTINCT FROM excluded.observed_generation
      OR agents.desired_revision IS DISTINCT FROM excluded.desired_revision
      OR agents.latest_successful_revision IS DISTINCT FROM excluded.latest_successful_revision
      OR agents.workload_image IS DISTINCT FROM excluded.workload_image
      OR agents.warnings IS DISTINCT FROM excluded.warnings
      OR agents.conditions IS DISTINCT FROM excluded.conditions
  )
`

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
		"id":                  id,
		"namespace":           namespace,
		"name":                name,
		"harness":             a.HarnessName,
		"template":            a.TemplateName,
		"generation":          a.Generation,
		"observed_generation": a.ObservedGeneration,
		"desired":             a.DesiredRevision,
		"successful":          a.LatestSuccessfulRevision,
		"image":               a.WorkloadImage,
		"warnings":            a.Warnings,
		"conditions":          conditions(a.Conditions),
	})
	if err != nil {
		return postgres.Classify(err)
	}
	return postgres.Classify(saveGrants(ctx, tx, namespace, a))
}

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
		if err := saveHarnessModels(ctx, tx, namespace, h); err != nil {
			return postgres.Classify(err)
		}
	}
	_, err = tx.Exec(ctx, relinkAgentsToHarness, key)
	return postgres.Classify(err)
}

const resolvedModel = `(
        SELECT id
        FROM model_configs
        WHERE namespace = @namespace
          AND namespace = @model_namespace
          AND name = @model_name
          AND @external_kind::text = ''
          AND archived_at IS NULL
    )`

const upsertModel = `
INSERT INTO model_configs (
    id,
    namespace,
    name,
    provider,
    model,
    observed_generation,
    conditions
) VALUES (
    @id,
    @namespace,
    @name,
    @provider,
    @model,
    @generation,
    @conditions
)
ON CONFLICT (id) DO UPDATE
SET
    provider = excluded.provider,
    model = excluded.model,
    observed_generation = excluded.observed_generation,
    conditions = excluded.conditions,
    last_seen_at = now(),
    archived_at = NULL
WHERE model_configs.namespace = excluded.namespace
  AND model_configs.name = excluded.name
  AND (
      model_configs.archived_at IS NOT NULL
      OR model_configs.provider IS DISTINCT FROM excluded.provider
      OR model_configs.model IS DISTINCT FROM excluded.model
      OR model_configs.observed_generation IS DISTINCT FROM excluded.observed_generation
      OR model_configs.conditions IS DISTINCT FROM excluded.conditions
  )
`

// SaveModel relinks in-scope references on active templates and Harnesses.
func (db *Repository) SaveModel(ctx context.Context, namespace, name string, m *agents.ModelConfig) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	var id *uuid.UUID
	if m != nil {
		id = &m.ID
	}
	key := pgx.StrictNamedArgs{
		"namespace": namespace,
		"name":      name,
		"id":        id,
	}
	_, err = tx.Exec(ctx, archiveConflictingModels, key)
	if err != nil {
		return postgres.Classify(err)
	}
	if m != nil {
		_, err = tx.Exec(ctx, upsertModel, pgx.StrictNamedArgs{
			"namespace":  namespace,
			"name":       name,
			"id":         id,
			"provider":   m.Provider,
			"model":      m.Model,
			"generation": m.ObservedGeneration,
			"conditions": conditions(m.Conditions),
		})
		if err != nil {
			return postgres.Classify(err)
		}
	}
	_, err = tx.Exec(ctx, relinkTemplateModels, key)
	if err != nil {
		return postgres.Classify(err)
	}
	_, err = tx.Exec(ctx, relinkHarnessModels, key)
	return postgres.Classify(err)
}

func saveHarnessModels(ctx context.Context, tx pgx.Tx, namespace string, h *agents.Harness) error {
	_, err := tx.Exec(ctx, deleteUnconfiguredHarnessModels, pgx.StrictNamedArgs{
		"id":       h.ID,
		"purposes": slices.Collect(maps.Keys(h.Models)),
	})
	if err != nil {
		return err
	}
	for purpose, ref := range h.Models {
		_, err = tx.Exec(ctx, upsertHarnessModel, pgx.StrictNamedArgs{
			"id":              h.ID,
			"namespace":       namespace,
			"purpose":         purpose,
			"model_namespace": ref.Namespace,
			"model_name":      ref.Name,
			"external_kind":   ref.ExternalKind,
		})
		if err != nil {
			return err
		}
	}
	return nil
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

// Reconcile the declared set in one statement, including an empty set.
// Restrict deletion to this Agent so an index lookup can find obsolete grants.
func saveGrants(ctx context.Context, tx pgx.Tx, namespace string, a *agents.Agent) error {
	names := make([]string, len(a.EgressPolicies))
	kinds := make([]string, len(a.EgressPolicies))
	for i, ref := range a.EgressPolicies {
		names[i], kinds[i] = ref.Name, ref.ExternalKind
	}
	_, err := tx.Exec(ctx, reconcileAgentEgressGrants, pgx.StrictNamedArgs{
		"agent":     uuid.UUID(a.ID),
		"namespace": namespace,
		"names":     names,
		"kinds":     kinds,
	})
	return err
}

const upsertPolicy = `
INSERT INTO egress_policies (
    id,
    namespace,
    name,
    destinations
) VALUES (
    @id,
    @namespace,
    @name,
    @destinations
)
ON CONFLICT (id) DO UPDATE
SET
    destinations = excluded.destinations,
    archived_at = NULL,
    last_seen_at = now()
WHERE egress_policies.namespace = excluded.namespace
  AND egress_policies.name = excluded.name
  AND (
      egress_policies.archived_at IS NOT NULL
      OR egress_policies.destinations IS DISTINCT FROM excluded.destinations
  )
`

// SavePolicy preserves historical grants and resolves active local references.
func (db *Repository) SavePolicy(ctx context.Context, namespace, name string, p *agents.EgressPolicy) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	var id *uuid.UUID
	if p != nil {
		id = &p.ID
	}
	key := pgx.StrictNamedArgs{
		"id":        id,
		"namespace": namespace,
		"name":      name,
	}
	_, err = tx.Exec(ctx, archiveConflictingPolicies, key)
	if err != nil {
		return postgres.Classify(err)
	}
	if p != nil {
		destinations := make([]map[string]any, 0, len(p.Destinations))
		for _, dest := range p.Destinations {
			destinations = append(destinations, map[string]any{"origin": dest.Origin, "headers": dest.Headers})
		}
		_, err = tx.Exec(ctx, upsertPolicy, pgx.StrictNamedArgs{
			"id":           id,
			"namespace":    namespace,
			"name":         name,
			"destinations": destinations,
		})
		if err != nil {
			return postgres.Classify(err)
		}
	}
	_, err = tx.Exec(ctx, relinkAgentEgressGrants, key)
	return postgres.Classify(err)
}
