// Package postgres persists reusable Agent teams.
package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/internal/teams"
	"github.com/ember-workbench/briquettes/pkg/pgxtx"
)

// Repository stores team configuration in a shared pool.
type Repository struct{ pool *pgxpool.Pool }

// New uses the caller-owned pool.
func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

const configurationLock = "team-configuration"

// Lock serializes team, repository assignment and reservation changes.
func (db *Repository) Lock(ctx context.Context) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended(@key,0))", pgx.StrictNamedArgs{"key": configurationLock})
	return postgres.Classify(err)
}

const teamColumns = "id, name, description, foreman_id, expert_ids, archived, version"

func scanTeam(row pgx.Row) (teams.Team, error) {
	var t teams.Team
	err := row.Scan(&t.ID, &t.Name, &t.Description, &t.Foreman, &t.Experts, &t.Archived, &t.Version)
	return t, postgres.Classify(err)
}

// Get reads a team by its stable identity.
func (db *Repository) Get(ctx context.Context, id uuid.UUID) (teams.Team, error) {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return teams.Team{}, err
	}
	return scanTeam(conn.QueryRow(ctx, "SELECT "+teamColumns+" FROM agent_teams WHERE id = @id", pgx.StrictNamedArgs{"id": id}))
}

// List reads all retained teams.
func (db *Repository) List(ctx context.Context) ([]teams.Team, error) {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return nil, err
	}
	rows, err := conn.Query(ctx, "SELECT "+teamColumns+" FROM agent_teams ORDER BY name")
	if err != nil {
		return nil, postgres.Classify(err)
	}
	defer rows.Close()
	items := []teams.Team{}
	for rows.Next() {
		item, err := scanTeam(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, postgres.Classify(rows.Err())
}

func args(t teams.Team) pgx.StrictNamedArgs {
	return pgx.StrictNamedArgs{"id": t.ID, "name": t.Name, "description": t.Description, "foreman": t.Foreman, "experts": t.Experts, "archived": t.Archived, "version": t.Version}
}

func classifyChange(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return apperr.ErrConflict
	}
	return postgres.Classify(err)
}

// Create inserts one team.
func (db *Repository) Create(ctx context.Context, t teams.Team) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "INSERT INTO agent_teams ("+teamColumns+") VALUES (@id,@name,@description,@foreman,@experts,@archived,@version)", args(t))
	return classifyChange(err)
}

// Update saves a team only at the specified version.
func (db *Repository) Update(ctx context.Context, t teams.Team) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return err
	}
	result, err := tx.Exec(ctx, `UPDATE agent_teams SET name=@name, description=@description, foreman_id=@foreman, expert_ids=@experts, archived=@archived, version=version+1 WHERE id=@id AND version=@version`, args(t))
	if err == nil && result.RowsAffected() == 0 {
		return apperr.ErrConflict
	}
	return classifyChange(err)
}

// RepositoryCount counts all assignments, including unavailable repositories.
func (db *Repository) RepositoryCount(ctx context.Context, id uuid.UUID) (int, error) {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return 0, err
	}
	var count int
	err = conn.QueryRow(ctx, "SELECT count(*) FROM repositories WHERE team_id=@id", pgx.StrictNamedArgs{"id": id}).Scan(&count)
	return count, postgres.Classify(err)
}
