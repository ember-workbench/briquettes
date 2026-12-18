// Package postgres persists authenticated actors.
package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/pkg/pgxtx"
)

// ActorRepository records identities independently of session credentials.
type ActorRepository struct{ pool *pgxpool.Pool }

// NewActorRepository uses the shared pool. The caller owns its lifetime.
func NewActorRepository(pool *pgxpool.Pool) *ActorRepository { return &ActorRepository{pool: pool} }

// RecordLogin refreshes the display name only from a freshly verified login.
func (db *ActorRepository) RecordLogin(ctx context.Context, actor actors.Actor) error {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	_, err = conn.Exec(ctx, insertActor+`
 ON CONFLICT (issuer,external_id) DO UPDATE SET display_name=excluded.display_name
 WHERE actors.display_name IS DISTINCT FROM excluded.display_name`, actorArgs(actor))
	return postgres.Classify(err)
}

const insertActor = `INSERT INTO actors(issuer,external_id,display_name)
 VALUES (@issuer,@external_id,@name)`

func actorArgs(actor actors.Actor) pgx.StrictNamedArgs {
	return pgx.StrictNamedArgs{"issuer": actor.Issuer, "external_id": actor.ID, "name": actor.Name}
}

// GetOrCreate returns the actor ID without replacing a current login with a stale session name.
func (db *ActorRepository) GetOrCreate(ctx context.Context, actor actors.Actor) (actors.ID, error) {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return 0, postgres.Classify(err)
	}
	_, err = tx.Exec(ctx, insertActor+" ON CONFLICT (issuer,external_id) DO NOTHING", actorArgs(actor))
	if err != nil {
		return 0, postgres.Classify(err)
	}
	var id actors.ID
	err = tx.QueryRow(ctx, `SELECT id FROM actors WHERE issuer=@issuer AND external_id=@external_id`,
		pgx.StrictNamedArgs{"issuer": actor.Issuer, "external_id": actor.ID}).Scan(&id)
	return id, postgres.Classify(err)
}
