package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ember-workbench/briquettes/internal/agents"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/pkg/pgxtx"
)

// SaveSandboxTemplate archives the previous occupant and retains the identity of the current template.
func (db *Repository) SaveSandboxTemplate(ctx context.Context, namespace, name string, t *agents.SandboxTemplate) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	var id *uuid.UUID
	if t != nil {
		id = &t.ID
	}
	_, err = tx.Exec(ctx, `UPDATE sandbox_templates SET archived_at=now()
        WHERE namespace=@namespace AND name=@name AND archived_at IS NULL AND id IS DISTINCT FROM @id::uuid`,
		pgx.StrictNamedArgs{"namespace": namespace, "name": name, "id": id})
	if err != nil || t == nil {
		return postgres.Classify(err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO sandbox_templates(id,namespace,name,readiness)
        VALUES (@id,@namespace,@name,@readiness)
        ON CONFLICT(id) DO UPDATE SET readiness=excluded.readiness, archived_at=NULL
        WHERE sandbox_templates.namespace=excluded.namespace AND sandbox_templates.name=excluded.name
        AND (sandbox_templates.archived_at IS NOT NULL OR sandbox_templates.readiness IS DISTINCT FROM excluded.readiness)`,
		pgx.StrictNamedArgs{"id": id, "namespace": namespace, "name": name, "readiness": t.Readiness})
	return postgres.Classify(err)
}

// ListSandboxTemplates returns retained template identities in the deployment namespace.
func (db *Queries) ListSandboxTemplates(ctx context.Context, namespace string) ([]agents.SandboxTemplateSummary, error) {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return nil, postgres.Classify(err)
	}
	rows, err := conn.Query(ctx, `SELECT id,name,readiness,archived_at IS NOT NULL AS archived
        FROM sandbox_templates WHERE namespace=@namespace ORDER BY name, archived, id`, pgx.StrictNamedArgs{"namespace": namespace})
	if err != nil {
		return nil, postgres.Classify(err)
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[agents.SandboxTemplateSummary])
	return items, postgres.Classify(err)
}

// GetSandboxTemplate reads one retained identity, including archived templates.
func (db *Queries) GetSandboxTemplate(ctx context.Context, namespace string, id uuid.UUID) (agents.SandboxTemplateSummary, error) {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return agents.SandboxTemplateSummary{}, postgres.Classify(err)
	}
	var item agents.SandboxTemplateSummary
	err = conn.QueryRow(ctx, `SELECT id,name,readiness,archived_at IS NOT NULL FROM sandbox_templates
        WHERE namespace=@namespace AND id=@id`, pgx.StrictNamedArgs{"namespace": namespace, "id": id}).Scan(&item.ID, &item.Name, &item.Readiness, &item.Archived)
	return item, postgres.Classify(err)
}
