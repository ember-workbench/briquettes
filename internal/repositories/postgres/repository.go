// Package postgres persists the repository catalogue.
package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/internal/repositories"
	"github.com/ember-workbench/briquettes/pkg/pgxtx"
)

const syncLock = "repository-catalogue"

// Repository stores installation observations in PostgreSQL.
type Repository struct {
	pool      *pgxpool.Pool
	namespace string
}

// New uses the caller's pool and deployment namespace.
func New(pool *pgxpool.Pool, namespace string) *Repository {
	return &Repository{pool: pool, namespace: namespace}
}

// LockSync locks the complete scan and publication in the same transaction.
func (db *Repository) LockSync(ctx context.Context) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended(@key,0))", pgx.StrictNamedArgs{"key": syncLock})
	return postgres.Classify(err)
}

// Replace publishes a complete catalogue while retaining inaccessible identities.
func (db *Repository) Replace(ctx context.Context, items []repositories.Repository) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	if _, err := tx.Exec(ctx, "UPDATE repositories SET available = false WHERE available"); err != nil {
		return postgres.Classify(err)
	}
	for _, r := range items {
		_, err := tx.Exec(ctx, `
INSERT INTO repositories (id, name, clone_url, default_branch, archived, available)
VALUES (@id, @name, @url, @branch, @archived, true)
ON CONFLICT (id) DO UPDATE SET name = excluded.name, clone_url = excluded.clone_url,
 default_branch = excluded.default_branch, archived = excluded.archived, available = true
`, pgx.StrictNamedArgs{"id": r.ID, "name": r.Name, "url": r.URL, "branch": r.DefaultBranch, "archived": r.Archived})
		if err != nil {
			return postgres.Classify(err)
		}
	}
	return nil
}

// List returns all retained repository observations.
func (db *Repository) List(ctx context.Context) ([]repositories.Repository, error) {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return nil, postgres.Classify(err)
	}
	rows, err := conn.Query(ctx, repositoryQuery+" ORDER BY r.name, r.id", pgx.StrictNamedArgs{"namespace": db.namespace})
	if err != nil {
		return nil, postgres.Classify(err)
	}
	items := []repositories.Repository{}
	defer rows.Close()
	for rows.Next() {
		r, err := scanRepository(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, r)
	}
	return items, postgres.Classify(rows.Err())
}

const repositoryQuery = `SELECT r.id, r.name, r.clone_url, r.default_branch, r.archived, r.available,
r.team_id, coalesce(t.name, ''), r.assignment_version, r.sandbox_template_id, coalesce(st.name,''),
coalesce(st.readiness,'unknown'), st.archived_at IS NOT NULL OR coalesce(st.namespace <> @namespace, false) FROM repositories r
LEFT JOIN agent_teams t ON r.team_id=t.id
LEFT JOIN sandbox_templates st ON st.id=r.sandbox_template_id`

// Get reads one retained repository.
func (db *Repository) Get(ctx context.Context, id string) (repositories.Repository, error) {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return repositories.Repository{}, err
	}
	return scanRepository(conn.QueryRow(ctx, repositoryQuery+" WHERE r.id=@id", pgx.StrictNamedArgs{"id": id, "namespace": db.namespace}))
}

func scanRepository(row pgx.Row) (repositories.Repository, error) {
	var r repositories.Repository
	err := row.Scan(&r.ID, &r.Name, &r.URL, &r.DefaultBranch, &r.Archived, &r.Available, &r.TeamID, &r.TeamName, &r.AssignmentVersion, &r.SandboxTemplateID, &r.SandboxTemplateName, &r.SandboxTemplateReadiness, &r.SandboxTemplateArchived)
	return r, postgres.Classify(err)
}

// Assign writes both selections if the version matches and the new template is active.
func (db *Repository) Assign(ctx context.Context, id string, assignment repositories.Assignment, version int64) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return err
	}
	result, err := tx.Exec(ctx, `UPDATE repositories SET team_id=@team, sandbox_template_id=@template, assignment_version=assignment_version+1
WHERE id=@id AND assignment_version=@version
AND (@template::uuid IS NULL OR @template IS NOT DISTINCT FROM sandbox_template_id OR EXISTS (
    SELECT 1 FROM sandbox_templates WHERE id=@template AND namespace=@namespace AND archived_at IS NULL FOR SHARE
))`, pgx.StrictNamedArgs{"team": assignment.TeamID, "template": assignment.SandboxTemplateID, "id": id, "version": version, "namespace": db.namespace})
	if err != nil {
		return postgres.Classify(err)
	}
	if result.RowsAffected() == 0 {
		if _, err := db.Get(ctx, id); err != nil {
			return err
		}
		return apperr.ErrConflict
	}
	return nil
}
