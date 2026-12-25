package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ember-workbench/briquettes/internal/agents"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/pkg/pgxtx"
)

const archivePromptLibrary = `
UPDATE prompt_libraries
SET archived_at = now()
WHERE namespace = @namespace
  AND name = @name
  AND archived_at IS NULL
RETURNING id
`

const upsertPromptLibrary = `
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
`

const updateTemplatePromptSources = `
UPDATE template_prompt_sources AS s
SET prompt_library_id = @id
FROM agent_templates AS t
WHERE t.id = s.agent_template_id
  AND t.namespace = @namespace
  AND t.archived_at IS NULL
  AND s.library_name = @name
  AND s.prompt_library_id IS DISTINCT FROM @id::uuid
`

const updateTemplateSystemPrompts = `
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
`

const reconcilePromptEntries = `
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
`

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
		err = tx.QueryRow(ctx, archivePromptLibrary, key).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
	} else {
		entries = l.Entries
		err = tx.QueryRow(ctx, upsertPromptLibrary, key).Scan(&id)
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
	_, err = tx.Exec(ctx, updateTemplatePromptSources, key)
	if err != nil {
		return postgres.Classify(err)
	}
	_, err = tx.Exec(ctx, updateTemplateSystemPrompts, key)
	return postgres.Classify(err)
}

func saveEntries(ctx context.Context, tx pgx.Tx, id uuid.UUID, entries map[string]string) error {
	keys := make([]string, 0, len(entries))
	bodies := make([]string, 0, len(entries))
	for key, body := range entries {
		keys = append(keys, key)
		bodies = append(bodies, body)
	}
	_, err := tx.Exec(ctx, reconcilePromptEntries, pgx.StrictNamedArgs{
		"id":     id,
		"keys":   keys,
		"bodies": bodies,
	})
	return err
}
