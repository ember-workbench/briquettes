package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ember-workbench/briquettes/internal/agents"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/pkg/pgxtx"
)

const archiveConflictingTemplates = `
UPDATE agent_templates
SET archived_at = now()
WHERE namespace = @namespace
  AND name = @name
  AND archived_at IS NULL
  AND id IS DISTINCT FROM @id::uuid
`

const resolveSubagentTemplateTargets = `
UPDATE template_subagents AS a
SET target_template_id = @id
FROM agent_templates AS parent
WHERE parent.id = a.agent_template_id
  AND parent.namespace = @namespace
  AND parent.archived_at IS NULL
  AND a.target_name = @name
  AND a.target_template_id IS DISTINCT FROM @id::uuid
`

const resolveAgentTemplates = `
UPDATE agents
SET agent_template_id = @id
WHERE namespace = @namespace
  AND agent_template_name = @name
  AND archived_at IS NULL
  AND agent_template_id IS DISTINCT FROM @id::uuid
`

const reconcileTemplatePromptSources = `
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
`

const reconcileTemplateSubagents = `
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
`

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
	_, err = tx.Exec(ctx, archiveConflictingTemplates, key)
	if err != nil {
		return postgres.Classify(err)
	}
	if t != nil {
		if err := writeTemplateConfiguration(ctx, tx, namespace, name, t); err != nil {
			return postgres.Classify(err)
		}
	}
	return postgres.Classify(resolveTemplateReferences(ctx, tx, key))
}

func writeTemplateConfiguration(ctx context.Context, tx pgx.Tx, namespace, name string, t *agents.AgentTemplate) error {
	var ref agents.ModelReference
	if t.Model != nil {
		ref = *t.Model
	}
	var prompt agents.PromptReference
	if t.PromptFrom != nil {
		prompt = *t.PromptFrom
	}
	_, err := tx.Exec(ctx, upsertTemplate, pgx.StrictNamedArgs{
		"library":         prompt.Library,
		"key":             prompt.Key,
		"prompt":          t.SystemPrompt,
		"model_namespace": ref.Namespace,
		"model_name":      ref.Name,
		"external_kind":   ref.ExternalKind,
		"namespace":       namespace,
		"name":            name,
		"id":              &t.ID,
		"description":     t.Description,
		"skills":          t.Skills,
		"structured":      t.StructuredOutput,
		"strict":          t.StrictOutput,
	})
	if err != nil {
		return err
	}
	if err := savePromptSources(ctx, tx, namespace, t); err != nil {
		return err
	}
	if err := saveBindings(ctx, tx, namespace, t); err != nil {
		return err
	}
	return saveSubagents(ctx, tx, namespace, t)
}

func resolveTemplateReferences(ctx context.Context, tx pgx.Tx, key pgx.StrictNamedArgs) error {
	_, err := tx.Exec(ctx, resolveSubagentTemplateTargets, key)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, resolveAgentTemplates, key)
	return err
}

func savePromptSources(ctx context.Context, tx pgx.Tx, namespace string, t *agents.AgentTemplate) error {
	names := make([]string, len(t.PromptSources))
	aliases := make([]string, len(t.PromptSources))
	for i, source := range t.PromptSources {
		names[i], aliases[i] = source.Name, source.Alias
	}
	_, err := tx.Exec(ctx, reconcileTemplatePromptSources, pgx.StrictNamedArgs{
		"namespace": namespace,
		"template":  t.ID,
		"names":     names,
		"aliases":   aliases,
	})
	return err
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
	_, err := tx.Exec(ctx, reconcileTemplateSubagents, pgx.StrictNamedArgs{"template": t.ID, "namespace": namespace, "refs": refs})
	return err
}
