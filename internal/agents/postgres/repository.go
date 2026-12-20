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
		"id":         id,
		"namespace":  namespace,
		"name":       name,
		"harness":    a.HarnessName,
		"template":   a.TemplateName,
		"generation": a.ObservedGeneration,
		"desired":    a.DesiredRevision,
		"successful": a.LatestSuccessfulRevision,
		"image":      a.WorkloadImage,
		"warnings":   a.Warnings,
		"conditions": conditions(a.Conditions),
	})
	return postgres.Classify(err)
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

const resolvedModel = `(
        SELECT id
        FROM model_configs
        WHERE namespace = @namespace
          AND namespace = @model_namespace
          AND name = @model_name
          AND @external_kind::text = ''
          AND archived_at IS NULL
    )`

const upsertTemplate = `
INSERT INTO agent_templates (
    id,
    namespace,
    name,
    description,
    skills,
    structured_output,
    strict_output,
    model_namespace,
    model_name,
    external_model_kind,
    model_config_id
) VALUES (
    @id,
    @namespace,
    @name,
    @description,
    COALESCE(@skills::text[], '{}'),
    @structured,
    @strict,
    NULLIF(@model_namespace, ''),
    NULLIF(@model_name, ''),
    NULLIF(@external_kind, ''),
    ` + resolvedModel + `
)
ON CONFLICT (id) DO UPDATE
SET
    description = excluded.description,
    skills = excluded.skills,
    structured_output = excluded.structured_output,
    strict_output = excluded.strict_output,
    model_namespace = excluded.model_namespace,
    model_name = excluded.model_name,
    external_model_kind = excluded.external_model_kind,
    model_config_id = excluded.model_config_id,
    last_seen_at = now(),
    archived_at = NULL
WHERE agent_templates.namespace = excluded.namespace
  AND agent_templates.name = excluded.name
  AND (
      agent_templates.archived_at IS NOT NULL
      OR agent_templates.model_namespace IS DISTINCT FROM excluded.model_namespace
      OR agent_templates.model_name IS DISTINCT FROM excluded.model_name
      OR agent_templates.external_model_kind IS DISTINCT FROM excluded.external_model_kind
      OR agent_templates.model_config_id IS DISTINCT FROM excluded.model_config_id
      OR agent_templates.description IS DISTINCT FROM excluded.description
      OR agent_templates.skills IS DISTINCT FROM excluded.skills
      OR agent_templates.structured_output IS DISTINCT FROM excluded.structured_output
      OR agent_templates.strict_output IS DISTINCT FROM excluded.strict_output
  )
`

// SaveTemplate preserves archived Agent links when replacing a shared template.
func (db *Repository) SaveTemplate(ctx context.Context, namespace, name string, t *agents.AgentTemplate) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	var id *uuid.UUID
	if t != nil {
		id = &t.ID
	}
	key := pgx.StrictNamedArgs{
		"namespace": namespace,
		"name":      name,
		"id":        id,
	}
	_, err = tx.Exec(ctx, `
UPDATE agent_templates
SET archived_at = now()
WHERE namespace = @namespace
  AND name = @name
  AND archived_at IS NULL
  AND id IS DISTINCT FROM @id::uuid
`, key)
	if err != nil {
		return postgres.Classify(err)
	}
	if t != nil {
		var ref agents.ModelReference
		if t.Model != nil {
			ref = *t.Model
		}
		_, err = tx.Exec(ctx, upsertTemplate, pgx.StrictNamedArgs{
			"model_namespace": ref.Namespace,
			"model_name":      ref.Name,
			"external_kind":   ref.ExternalKind,
			"namespace":       namespace,
			"name":            name,
			"id":              id,
			"description":     t.Description,
			"skills":          t.Skills,
			"structured":      t.StructuredOutput,
			"strict":          t.StrictOutput,
		})
		if err != nil {
			return postgres.Classify(err)
		}
	}
	_, err = tx.Exec(ctx, `
UPDATE agents
SET agent_template_id = @id
WHERE namespace = @namespace
  AND agent_template_name = @name
  AND archived_at IS NULL
  AND agent_template_id IS DISTINCT FROM @id::uuid
`, key)
	return postgres.Classify(err)
}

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
	_, err = tx.Exec(ctx, `
UPDATE model_configs
SET archived_at = now()
WHERE namespace = @namespace
  AND name = @name
  AND archived_at IS NULL
  AND id IS DISTINCT FROM @id::uuid
`, key)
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
	_, err = tx.Exec(ctx, `
UPDATE agent_templates
SET model_config_id = @id
WHERE namespace = @namespace
  AND archived_at IS NULL
  AND model_namespace = @namespace
  AND model_name = @name
  AND external_model_kind IS NULL
  AND model_config_id IS DISTINCT FROM @id::uuid
`, key)
	if err != nil {
		return postgres.Classify(err)
	}
	_, err = tx.Exec(ctx, `
UPDATE harness_models AS hm
SET model_config_id = @id
FROM harnesses AS h
WHERE h.id = hm.harness_id
  AND h.namespace = @namespace
  AND h.archived_at IS NULL
  AND hm.model_namespace = @namespace
  AND hm.model_name = @name
  AND hm.external_model_kind IS NULL
  AND hm.model_config_id IS DISTINCT FROM @id::uuid
`, key)
	return postgres.Classify(err)
}

func saveHarnessModels(ctx context.Context, tx pgx.Tx, namespace string, h *agents.Harness) error {
	_, err := tx.Exec(ctx, `
DELETE FROM harness_models
WHERE harness_id = @id
  AND purpose <> ALL(COALESCE(@purposes::text[], '{}'))
`, pgx.StrictNamedArgs{
		"id":       h.ID,
		"purposes": slices.Collect(maps.Keys(h.Models)),
	})
	if err != nil {
		return err
	}
	for purpose, ref := range h.Models {
		_, err = tx.Exec(ctx, `
INSERT INTO harness_models (
    harness_id,
    purpose,
    model_namespace,
    model_name,
    external_model_kind,
    model_config_id
) VALUES (
    @id,
    @purpose,
    @model_namespace,
    @model_name,
    NULLIF(@external_kind, ''),
    `+resolvedModel+`
)
ON CONFLICT (harness_id, purpose) DO UPDATE
SET
    model_namespace = excluded.model_namespace,
    model_name = excluded.model_name,
    external_model_kind = excluded.external_model_kind,
    model_config_id = excluded.model_config_id
WHERE harness_models.model_namespace IS DISTINCT FROM excluded.model_namespace
   OR harness_models.model_name IS DISTINCT FROM excluded.model_name
   OR harness_models.external_model_kind IS DISTINCT FROM excluded.external_model_kind
   OR harness_models.model_config_id IS DISTINCT FROM excluded.model_config_id
`, pgx.StrictNamedArgs{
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
