// Package postgres provides the guarded renewal operation for SCS sessions.
package postgres

import (
	"context"
	"time"

	"github.com/alexedwards/scs/pgxstore"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ember-workbench/briquettes/internal/auth/github"
	"github.com/ember-workbench/briquettes/internal/postgres"
)

// RenewalStore reuses SCS's PostgreSQL store for reading, revoking and cleaning
// up sessions. Renewal must update an existing row without recreating a session
// revoked by a concurrent sign-out.
type RenewalStore struct {
	*pgxstore.PostgresStore
	pool *pgxpool.Pool
}

// NewRenewalStore uses the same pool and sessions table as the supplied SCS store.
// The caller retains ownership of both dependencies.
func NewRenewalStore(pool *pgxpool.Pool, store *pgxstore.PostgresStore) *RenewalStore {
	return &RenewalStore{PostgresStore: store, pool: pool}
}

// CheckSchema verifies session storage before the browser listener accepts traffic.
func (db *RenewalStore) CheckSchema(ctx context.Context) error {
	_, err := db.pool.Exec(ctx, `SELECT token, data, expiry FROM sessions LIMIT 0`)
	return postgres.Classify(err)
}

// CommitCtx renews an existing live SCS session. Preserve whichever renewal
// expires later and reject expired or deleted sessions.
func (db *RenewalStore) CommitCtx(ctx context.Context, token string, data []byte, expiry time.Time) error {
	result, err := db.pool.Exec(ctx, `UPDATE sessions SET
		data = CASE WHEN @expiry >= expiry THEN @data ELSE data END,
		expiry = GREATEST(expiry, @expiry)
		WHERE token = @token AND expiry > clock_timestamp() AND @expiry > clock_timestamp()`,
		pgx.StrictNamedArgs{"token": token, "data": data, "expiry": expiry})
	if err != nil {
		return postgres.Classify(err)
	}
	if result.RowsAffected() == 0 {
		return github.ErrUnauthorized
	}
	return nil
}
