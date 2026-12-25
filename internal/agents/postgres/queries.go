package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ember-workbench/briquettes/internal/agents"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/pkg/pgxtx"
)

// Queries reads the catalogue using the caller's transaction when present.
type Queries struct{ pool *pgxpool.Pool }

// NewQueries borrows the shared pool for catalogue reads.
func NewQueries(pool *pgxpool.Pool) *Queries { return &Queries{pool: pool} }

const activeCatalogueKeys = `
SELECT
    @agent::text,
    name
FROM agents
WHERE namespace = @namespace
  AND archived_at IS NULL
UNION ALL
SELECT
    @policy::text,
    name
FROM egress_policies
WHERE namespace = @namespace
  AND archived_at IS NULL
UNION ALL
SELECT
    @library::text,
    name
FROM prompt_libraries
WHERE namespace = @namespace
  AND archived_at IS NULL
UNION ALL
SELECT
    @model::text,
    name
FROM model_configs
WHERE namespace = @namespace
  AND archived_at IS NULL
UNION ALL
SELECT
    @template::text,
    name
FROM agent_templates
WHERE namespace = @namespace
  AND archived_at IS NULL
UNION ALL
SELECT
    @harness::text,
    name
FROM harnesses
WHERE namespace = @namespace
  AND archived_at IS NULL
UNION ALL
SELECT @sandbox_template::text, name
FROM sandbox_templates
WHERE namespace = @namespace AND archived_at IS NULL
`

// Active returns the keys to recheck for deletions missed while offline.
func (db *Queries) Active(ctx context.Context, namespace string) ([]agents.Key, error) {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return nil, postgres.Classify(err)
	}
	rows, err := conn.Query(ctx, activeCatalogueKeys, pgx.StrictNamedArgs{
		"agent":            agents.AgentKind,
		"policy":           agents.PolicyKind,
		"template":         agents.TemplateKind,
		"library":          agents.LibraryKind,
		"model":            agents.ModelKind,
		"harness":          agents.HarnessKind,
		"sandbox_template": agents.SandboxTemplateKind,
		"namespace":        namespace,
	})
	if err != nil {
		return nil, postgres.Classify(err)
	}
	keys, err := pgx.CollectRows(rows, pgx.RowToStructByPos[agents.Key])
	return keys, postgres.Classify(err)
}

// ActiveAgentIDs reads one roster snapshot in the caller's reservation transaction.
// Missing and archived names are omitted. Health has no bearing on identity.
func (db *Queries) ActiveAgentIDs(ctx context.Context, namespace string, names []string) (map[string]agents.ID, error) {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return nil, postgres.Classify(err)
	}
	rows, err := tx.Query(ctx, `
SELECT
    name,
    id
FROM agents
WHERE namespace = @namespace
  AND name = ANY(@names::text[])
  AND archived_at IS NULL
`, pgx.StrictNamedArgs{"namespace": namespace, "names": names})
	if err != nil {
		return nil, postgres.Classify(err)
	}
	defer rows.Close()
	ids := make(map[string]agents.ID, len(names))
	for rows.Next() {
		var name string
		var id agents.ID
		if err := rows.Scan(&name, &id); err != nil {
			return nil, postgres.Classify(err)
		}
		ids[name] = id
	}
	return ids, postgres.Classify(rows.Err())
}
