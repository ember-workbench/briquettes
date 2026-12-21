// Package postgres persists the repository catalogue.
package postgres

import (
	"context"

	"github.com/google/uuid"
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
	pool *pgxpool.Pool
}

// New uses the caller's pool.
func New(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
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
	rows, err := conn.Query(ctx, repositoryQuery+" ORDER BY r.name, r.id")
	if err != nil {
		return nil, postgres.Classify(err)
	}
	items := []repositories.Repository{}
	defer rows.Close()
	for rows.Next() {
		var r repositories.Repository
		if err := rows.Scan(&r.ID, &r.Name, &r.URL, &r.DefaultBranch, &r.Archived, &r.Available, &r.TeamID, &r.TeamName, &r.AssignmentVersion); err != nil {
			return nil, postgres.Classify(err)
		}
		items = append(items, r)
	}
	return items, postgres.Classify(rows.Err())
}

const repositoryQuery = `SELECT r.id, r.name, r.clone_url, r.default_branch, r.archived, r.available,
r.team_id, coalesce(t.name, ''), r.assignment_version FROM repositories r
LEFT JOIN agent_teams t ON r.team_id=t.id`

// Get reads one retained repository.
func (db *Repository) Get(ctx context.Context, id string) (repositories.Repository, error) {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return repositories.Repository{}, err
	}
	var r repositories.Repository
	err = conn.QueryRow(ctx, repositoryQuery+" WHERE r.id=@id", pgx.StrictNamedArgs{"id": id}).
		Scan(&r.ID, &r.Name, &r.URL, &r.DefaultBranch, &r.Archived, &r.Available, &r.TeamID, &r.TeamName, &r.AssignmentVersion)
	return r, postgres.Classify(err)
}

// Assign writes the new team and increments only the assignment version.
func (db *Repository) Assign(ctx context.Context, id string, team *uuid.UUID, version int64) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return err
	}
	result, err := tx.Exec(ctx, "UPDATE repositories SET team_id=@team, assignment_version=assignment_version+1 WHERE id=@id AND assignment_version=@version", pgx.StrictNamedArgs{"team": team, "id": id, "version": version})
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
