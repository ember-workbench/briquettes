// Package postgres persists the shared Agent catalogue.
package postgres

import (
	"context"
	"errors"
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
    system_prompt,
    prompt_library_name,
    prompt_key,
    system_prompt_entry_id,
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
    NULLIF(@prompt, ''),
    NULLIF(@library, ''),
    NULLIF(@key, ''),
    (
        SELECT e.id
        FROM prompt_entries AS e
        JOIN prompt_libraries AS l ON l.id = e.prompt_library_id
        WHERE l.namespace = @namespace
          AND l.name = @library
          AND l.archived_at IS NULL
          AND e.key = @key
          AND e.archived_at IS NULL
    ),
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
    system_prompt = excluded.system_prompt,
    prompt_library_name = excluded.prompt_library_name,
    prompt_key = excluded.prompt_key,
    system_prompt_entry_id = excluded.system_prompt_entry_id,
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
      OR agent_templates.system_prompt IS DISTINCT FROM excluded.system_prompt
      OR agent_templates.prompt_library_name IS DISTINCT FROM excluded.prompt_library_name
      OR agent_templates.prompt_key IS DISTINCT FROM excluded.prompt_key
      OR agent_templates.system_prompt_entry_id IS DISTINCT FROM excluded.system_prompt_entry_id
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
		var prompt agents.PromptReference
		if t.PromptFrom != nil {
			prompt = *t.PromptFrom
		}
		_, err = tx.Exec(ctx, upsertTemplate, pgx.StrictNamedArgs{
			"library":         prompt.Library,
			"key":             prompt.Key,
			"prompt":          t.SystemPrompt,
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
		if err := savePromptSources(ctx, tx, namespace, t); err != nil {
			return postgres.Classify(err)
		}
		if err := saveBindings(ctx, tx, namespace, t); err != nil {
			return postgres.Classify(err)
		}
		if err := saveSubagents(ctx, tx, namespace, t); err != nil {
			return postgres.Classify(err)
		}
	}
	_, err = tx.Exec(ctx, `
UPDATE template_subagents AS a
SET target_template_id = @id
FROM agent_templates AS parent
WHERE parent.id = a.agent_template_id
  AND parent.namespace = @namespace
  AND parent.archived_at IS NULL
  AND a.target_name = @name
  AND a.target_template_id IS DISTINCT FROM @id::uuid
`, key)
	if err != nil {
		return postgres.Classify(err)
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

// Reconcile the declared set in one statement, including an empty set.
// Restrict deletion to this Agent so an index lookup can find obsolete grants.
func saveGrants(ctx context.Context, tx pgx.Tx, namespace string, a *agents.Agent) error {
	names := make([]string, len(a.EgressPolicies))
	kinds := make([]string, len(a.EgressPolicies))
	for i, ref := range a.EgressPolicies {
		names[i], kinds[i] = ref.Name, ref.ExternalKind
	}
	_, err := tx.Exec(ctx, `
WITH removed AS (
    DELETE FROM agent_egress_policy
    WHERE agent_id = @agent
      AND policy_name <> ALL(@names::text[])
)
INSERT INTO agent_egress_policy (
    agent_id,
    policy_name,
    external_kind,
    egress_policy_id
)
SELECT
    @agent,
    refs.name,
    NULLIF(refs.kind, ''),
    p.id
FROM unnest(@names::text[], @kinds::text[]) AS refs(name, kind)
LEFT JOIN egress_policies AS p
  ON p.namespace = @namespace
 AND p.name = refs.name
 AND refs.kind = ''
 AND p.archived_at IS NULL
ON CONFLICT (agent_id, policy_name) DO UPDATE
SET
    external_kind = excluded.external_kind,
    egress_policy_id = excluded.egress_policy_id
WHERE agent_egress_policy.external_kind IS DISTINCT FROM excluded.external_kind
   OR agent_egress_policy.egress_policy_id IS DISTINCT FROM excluded.egress_policy_id
`, pgx.StrictNamedArgs{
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
	_, err = tx.Exec(ctx, `
UPDATE egress_policies
SET archived_at = now()
WHERE namespace = @namespace
  AND name = @name
  AND archived_at IS NULL
  AND id IS DISTINCT FROM @id::uuid
`, key)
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
	_, err = tx.Exec(ctx, `
UPDATE agent_egress_policy AS g
SET egress_policy_id = @id
FROM agents AS a
WHERE a.id = g.agent_id
  AND a.namespace = @namespace
  AND a.archived_at IS NULL
  AND g.policy_name = @name
  AND g.external_kind IS NULL
  AND g.egress_policy_id IS DISTINCT FROM @id::uuid
`, key)
	return postgres.Classify(err)
}

func savePromptSources(ctx context.Context, tx pgx.Tx, namespace string, t *agents.AgentTemplate) error {
	names := make([]string, len(t.PromptSources))
	aliases := make([]string, len(t.PromptSources))
	for i, source := range t.PromptSources {
		names[i], aliases[i] = source.Name, source.Alias
	}
	_, err := tx.Exec(ctx, `
WITH removed AS (
    DELETE FROM template_prompt_sources
    WHERE agent_template_id = @template
      AND library_name <> ALL(@names::text[])
)
INSERT INTO template_prompt_sources (
    agent_template_id,
    library_name,
    alias,
    prompt_library_id
)
SELECT
    @template,
    refs.name,
    NULLIF(refs.alias, ''),
    l.id
FROM unnest(@names::text[], @aliases::text[]) AS refs(name, alias)
LEFT JOIN prompt_libraries AS l
  ON l.namespace = @namespace
 AND l.name = refs.name
 AND l.archived_at IS NULL
ON CONFLICT (agent_template_id, library_name) DO UPDATE
SET
    alias = excluded.alias,
    prompt_library_id = excluded.prompt_library_id
WHERE template_prompt_sources.alias IS DISTINCT FROM excluded.alias
   OR template_prompt_sources.prompt_library_id IS DISTINCT FROM excluded.prompt_library_id
`, pgx.StrictNamedArgs{
		"namespace": namespace,
		"template":  t.ID,
		"names":     names,
		"aliases":   aliases,
	})
	return err
}

// SaveLibrary archives removed entries and resolves the active templates
// that refer to this library, all in the caller's transaction.
func (db *Repository) SaveLibrary(ctx context.Context, namespace, name string, l *agents.PromptLibrary) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	key := pgx.StrictNamedArgs{
		"namespace": namespace,
		"name":      name,
	}
	var id uuid.UUID
	var entries map[string]string
	if l == nil {
		err = tx.QueryRow(ctx, `
UPDATE prompt_libraries
SET archived_at = now()
WHERE namespace = @namespace
  AND name = @name
  AND archived_at IS NULL
RETURNING id
`, key).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
	} else {
		entries = l.Entries
		err = tx.QueryRow(ctx, `
WITH restored AS (
    INSERT INTO prompt_libraries (
        namespace,
        name
    ) VALUES (
        @namespace,
        @name
    )
    ON CONFLICT (namespace, name) DO UPDATE
    SET
        archived_at = NULL,
        last_seen_at = now()
    WHERE prompt_libraries.archived_at IS NOT NULL
    RETURNING id
)
SELECT id
FROM restored
UNION ALL
SELECT id
FROM prompt_libraries
WHERE namespace = @namespace
  AND name = @name
  AND archived_at IS NULL
`, key).Scan(&id)
	}
	if err != nil {
		return postgres.Classify(err)
	}
	if err := saveEntries(ctx, tx, id, entries); err != nil {
		return postgres.Classify(err)
	}
	if l == nil {
		key["id"] = nil
	} else {
		key["id"] = id
	}
	_, err = tx.Exec(ctx, `
UPDATE template_prompt_sources AS s
SET prompt_library_id = @id
FROM agent_templates AS t
WHERE t.id = s.agent_template_id
  AND t.namespace = @namespace
  AND t.archived_at IS NULL
  AND s.library_name = @name
  AND s.prompt_library_id IS DISTINCT FROM @id::uuid
`, key)
	if err != nil {
		return postgres.Classify(err)
	}
	_, err = tx.Exec(ctx, `
WITH resolved AS (
    SELECT
        t.id,
        e.id AS entry_id
    FROM agent_templates AS t
    LEFT JOIN prompt_entries AS e
      ON e.prompt_library_id = @id
     AND e.key = t.prompt_key
     AND e.archived_at IS NULL
    WHERE t.namespace = @namespace
      AND t.prompt_library_name = @name
      AND t.archived_at IS NULL
)
UPDATE agent_templates AS t
SET system_prompt_entry_id = resolved.entry_id
FROM resolved
WHERE t.id = resolved.id
  AND t.system_prompt_entry_id IS DISTINCT FROM resolved.entry_id
`, key)
	return postgres.Classify(err)
}

func saveEntries(ctx context.Context, tx pgx.Tx, id uuid.UUID, entries map[string]string) error {
	keys := make([]string, 0, len(entries))
	bodies := make([]string, 0, len(entries))
	for key, body := range entries {
		keys = append(keys, key)
		bodies = append(bodies, body)
	}
	_, err := tx.Exec(ctx, `
WITH removed AS (
    UPDATE prompt_entries
    SET archived_at = now()
    WHERE prompt_library_id = @id
      AND archived_at IS NULL
      AND key <> ALL(@keys::text[])
)
INSERT INTO prompt_entries (
    prompt_library_id,
    key,
    body
)
SELECT
    @id,
    entries.key,
    entries.body
FROM unnest(@keys::text[], @bodies::text[]) AS entries(key, body)
ON CONFLICT (prompt_library_id, key) DO UPDATE
SET
    body = excluded.body,
    archived_at = NULL,
    last_seen_at = now()
WHERE prompt_entries.archived_at IS NOT NULL
   OR prompt_entries.body IS DISTINCT FROM excluded.body
`, pgx.StrictNamedArgs{
		"id":     id,
		"keys":   keys,
		"bodies": bodies,
	})
	return err
}

// SaveDiscovery reconciles the authorized namespace result in the caller's
// transaction. The natural keys keep IDs stable through archival and return.
func (db *Repository) SaveDiscovery(ctx context.Context, namespace string, servers []agents.MCPServer) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	type endpointRow struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
	}
	type toolRow struct {
		Kind        string `json:"kind"`
		Server      string `json:"server"`
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	endpoints := make([]endpointRow, 0, len(servers))
	tools := make([]toolRow, 0)
	for _, server := range servers {
		endpoints = append(endpoints, endpointRow{Kind: server.GroupKind, Name: server.Name})
		for _, tool := range server.Tools {
			tools = append(tools, toolRow{Kind: server.GroupKind, Server: server.Name, Name: tool.Name, Description: tool.Description})
		}
	}
	_, err = tx.Exec(ctx, `
WITH observed AS (
    SELECT kind, name
    FROM jsonb_to_recordset(@servers::jsonb) AS x(kind text, name text)
), removed AS (
    UPDATE mcp_servers AS s
    SET archived_at = now()
    WHERE s.namespace = @namespace
      AND s.archived_at IS NULL
      AND NOT EXISTS (
          SELECT 1
          FROM observed AS o
          WHERE o.kind = s.group_kind
            AND o.name = s.name
      )
)
INSERT INTO mcp_servers (
    namespace,
    group_kind,
    name
)
SELECT
    @namespace,
    kind,
    name
FROM observed
ON CONFLICT (namespace, group_kind, name) DO UPDATE
SET
    archived_at = NULL,
    last_seen_at = now()
WHERE mcp_servers.archived_at IS NOT NULL
`, pgx.StrictNamedArgs{"namespace": namespace, "servers": endpoints})
	if err != nil {
		return postgres.Classify(err)
	}
	_, err = tx.Exec(ctx, `
WITH observed AS (
    SELECT
        s.id AS server_id,
        x.name,
        x.description
    FROM jsonb_to_recordset(@tools::jsonb) AS x(
        kind text,
        server text,
        name text,
        description text
    )
    JOIN mcp_servers AS s
      ON s.namespace = @namespace
     AND s.group_kind = x.kind
     AND s.name = x.server
), removed AS (
    UPDATE mcp_tools AS t
    SET archived_at = now()
    FROM mcp_servers AS s
    WHERE s.namespace = @namespace
      AND s.id = t.mcp_server_id
      AND t.archived_at IS NULL
      AND NOT EXISTS (
          SELECT 1
          FROM observed AS o
          WHERE o.server_id = s.id
            AND o.name = t.name
      )
)
INSERT INTO mcp_tools (
    mcp_server_id,
    name,
    description
)
SELECT
    server_id,
    name,
    description
FROM observed
ON CONFLICT (mcp_server_id, name) DO UPDATE
SET
    description = excluded.description,
    archived_at = NULL,
    last_seen_at = now()
WHERE mcp_tools.archived_at IS NOT NULL
   OR mcp_tools.description IS DISTINCT FROM excluded.description
`, pgx.StrictNamedArgs{"namespace": namespace, "tools": tools})
	if err != nil {
		return postgres.Classify(err)
	}
	_, err = tx.Exec(ctx, `
UPDATE template_mcp_bindings AS b
SET mcp_server_id = CASE WHEN s.archived_at IS NULL THEN s.id END
FROM agent_templates AS t, mcp_servers AS s
WHERE t.id = b.agent_template_id
  AND t.namespace = @namespace
  AND t.archived_at IS NULL
  AND s.namespace = t.namespace
  AND s.namespace = b.server_namespace
  AND s.group_kind = b.group_kind
  AND s.name = b.server_name
  AND b.mcp_server_id IS DISTINCT FROM CASE WHEN s.archived_at IS NULL THEN s.id END
`, pgx.StrictNamedArgs{"namespace": namespace})
	return postgres.Classify(err)
}

func saveBindings(ctx context.Context, tx pgx.Tx, namespace string, t *agents.AgentTemplate) error {
	_, err := tx.Exec(ctx, `
DELETE FROM template_mcp_bindings
WHERE agent_template_id = @template
  AND position >= @count
`, pgx.StrictNamedArgs{"template": t.ID, "count": len(t.MCP)})
	if err != nil {
		return err
	}
	for position, b := range t.MCP {
		_, err = tx.Exec(ctx, `
INSERT INTO template_mcp_bindings AS b (
    agent_template_id,
    position,
    server_namespace,
    group_kind,
    server_name,
    mcp_server_id,
    all_tools,
    require_approval
) VALUES (
    @template,
    @position,
    @server_namespace,
    @kind,
    @name,
    (
        SELECT id
        FROM mcp_servers
        WHERE namespace = @namespace
          AND namespace = @server_namespace
          AND group_kind = @kind
          AND name = @name
          AND archived_at IS NULL
    ),
    @all_tools,
    @approval
)
ON CONFLICT (agent_template_id, position) DO UPDATE
SET
    server_namespace = excluded.server_namespace,
    group_kind = excluded.group_kind,
    server_name = excluded.server_name,
    mcp_server_id = excluded.mcp_server_id,
    all_tools = excluded.all_tools,
    require_approval = excluded.require_approval
WHERE b IS DISTINCT FROM excluded
`, pgx.StrictNamedArgs{
			"template":         t.ID,
			"position":         position,
			"server_namespace": b.Namespace,
			"namespace":        namespace,
			"kind":             b.GroupKind,
			"name":             b.Name,
			"all_tools":        len(b.Tools) == 0,
			"approval":         b.RequireApproval,
		})
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
WITH selected AS (
    SELECT unnest(@names::text[]) AS name
), removed AS (
    DELETE FROM template_tool_selections
    WHERE agent_template_id = @template
      AND position = @position
      AND name NOT IN (SELECT name FROM selected)
)
INSERT INTO template_tool_selections (
    agent_template_id,
    position,
    name
)
SELECT
    @template,
    @position,
    name
FROM selected
ON CONFLICT DO NOTHING
`, pgx.StrictNamedArgs{"template": t.ID, "position": position, "names": b.Tools})
		if err != nil {
			return err
		}
	}
	return nil
}

func saveSubagents(ctx context.Context, tx pgx.Tx, namespace string, t *agents.AgentTemplate) error {
	type subagentRow struct {
		Position int    `json:"position"`
		Alias    string `json:"alias"`
		Mode     string `json:"mode"`
		Target   string `json:"target"`
	}
	refs := make([]subagentRow, 0, len(t.Subagents))
	for i, a := range t.Subagents {
		refs = append(refs, subagentRow{Position: i, Alias: a.Alias, Mode: a.Mode, Target: a.Template})
	}
	_, err := tx.Exec(ctx, `
WITH refs AS (
    SELECT
        position,
        alias,
        mode,
        target
    FROM jsonb_to_recordset(@refs::jsonb) AS x(
        position integer,
        alias text,
        mode text,
        target text
    )
), removed AS (
    DELETE FROM template_subagents
    WHERE agent_template_id = @template
      AND position NOT IN (SELECT position FROM refs)
)
INSERT INTO template_subagents AS a (
    agent_template_id,
    position,
    alias,
    mode,
    target_name,
    target_template_id
)
SELECT
    @template,
    r.position,
    r.alias,
    r.mode,
    r.target,
    t.id
FROM refs AS r
LEFT JOIN agent_templates AS t
  ON t.namespace = @namespace
 AND t.name = r.target
 AND t.archived_at IS NULL
ON CONFLICT (agent_template_id, position) DO UPDATE
SET
    alias = excluded.alias,
    mode = excluded.mode,
    target_name = excluded.target_name,
    target_template_id = excluded.target_template_id
WHERE a IS DISTINCT FROM excluded
`, pgx.StrictNamedArgs{"template": t.ID, "namespace": namespace, "refs": refs})
	return err
}
