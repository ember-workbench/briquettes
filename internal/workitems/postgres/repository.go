// Package postgres stores work items and their atomic lifecycle changes.
package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/pgxtx"
)

// Repository stores work items and their assignments.
type Repository struct{ pool *pgxpool.Pool }

// NewRepository uses the shared pool. The caller owns its lifetime.
func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

// Create reports whether this request created a new reservation.
func (db *Repository) Create(ctx context.Context, creator actors.ID, requestID workitems.RequestID, w workitems.WorkItem, teamName string) (bool, error) {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return false, postgres.Classify(err)
	}
	result, err := tx.Exec(ctx, createReservation, pgx.StrictNamedArgs{
		"id": w.ID, "creator": creator, "request": requestID,
		"title": w.Title, "description": w.Description, "status": w.Status, "reason": w.StatusReason,
		"repo_id": w.Repository.ID, "repo": w.Repository.Name, "url": w.Repository.URL, "branch": w.Repository.BaseBranch,
		"team": w.Team, "name": teamName,
	})
	if err != nil || result.RowsAffected() == 0 {
		return false, postgres.Classify(err)
	}
	return true, nil
}

const createReservation = `
INSERT INTO work_items (
    id,
    created_by,
    request_id,
    title,
    description,
    status,
    status_reason,
    repository_id,
    repository_name,
    repository_url,
    base_branch,
    team_key,
    team_name
) VALUES (
    @id,
    @creator,
    @request,
    @title,
    @description,
    @status,
    @reason,
    @repo_id,
    @repo,
    @url,
    @branch,
    @team,
    @name
)
ON CONFLICT (created_by, request_id) DO NOTHING
`

// GetReservation includes items awaiting their foreman session.
func (db *Repository) GetReservation(ctx context.Context, id workitems.ID) (workitems.WorkItem, error) {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return workitems.WorkItem{}, postgres.Classify(err)
	}
	return scanReservation(tx.QueryRow(ctx, reservationQuery+"WHERE w.id = @item", pgx.StrictNamedArgs{"item": id}))
}

// UpdateStatus records the outcome, actor and closure time together.
func (db *Repository) UpdateStatus(ctx context.Context, id workitems.ID, status workitems.Status, summary string, by actors.ID) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	_, err = tx.Exec(ctx, `
		UPDATE work_items
		SET status = @status, status_reason = NULL, summary = @summary, closed_by = @actor, closed_at = clock_timestamp()
		WHERE id = @item`, pgx.StrictNamedArgs{"item": id, "actor": by, "status": status, "summary": summary})
	return postgres.Classify(err)
}

// UpdateStartup records the startup outcome without changing closure fields.
func (db *Repository) UpdateStartup(ctx context.Context, id workitems.ID, status workitems.Status, reason *workitems.StatusReason) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	_, err = tx.Exec(ctx, `
		UPDATE work_items SET status = @status, status_reason = @reason WHERE id = @item`,
		pgx.StrictNamedArgs{"item": id, "status": status, "reason": reason})
	return postgres.Classify(err)
}

// CheckSchema verifies work-item storage before accepting traffic.
func (db *Repository) CheckSchema(ctx context.Context) error {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	_, err = conn.Exec(ctx, `
SELECT
    w.id,
    w.status_reason,
    w.created_by,
    w.team_key,
    w.repository_id,
    w.team_name,
    w.closed_by,
    w.closed_at,
    d.id,
    e.agent_id,
    e.prepared_revision
FROM work_items AS w
JOIN delegations AS d ON d.work_item_id = w.id
JOIN work_item_experts AS e ON e.work_item_id = w.id
LIMIT 0
`)
	return postgres.Classify(err)
}

const reservationQuery = `
SELECT
    w.id,
    w.title,
    w.description,
    w.repository_id,
    w.repository_name,
    w.repository_url,
    w.base_branch,
    w.status,
    w.status_reason,
    w.summary,
    w.team_key,
    f.expert_id,
    f.agent_id,
    coalesce(f.session_id, ''),
    coalesce(f.prepared_revision, '')
FROM work_items AS w
JOIN work_item_experts AS f
  ON f.work_item_id = w.id
 AND f.is_foreman
`

func scanReservation(row pgx.Row) (workitems.WorkItem, error) {
	var w workitems.WorkItem
	err := row.Scan(&w.ID, &w.Title, &w.Description,
		&w.Repository.ID, &w.Repository.Name, &w.Repository.URL, &w.Repository.BaseBranch,
		&w.Status, &w.StatusReason, &w.Summary, &w.Team,
		&w.Foreman.ExpertID, &w.Foreman.AgentID, &w.Foreman.SessionID, &w.Foreman.PreparedRevision)
	return w, postgres.Classify(err)
}

// GetByRequest recovers an earlier creation even after the repository was removed.
func (db *Repository) GetByRequest(ctx context.Context, issuer, actorID string, requestID workitems.RequestID) (workitems.WorkItem, error) {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return workitems.WorkItem{}, postgres.Classify(err)
	}
	return scanReservation(conn.QueryRow(ctx, reservationQuery+`
JOIN actors AS creator ON creator.id = w.created_by
WHERE creator.issuer = @issuer
  AND creator.external_id = @actor
  AND w.request_id = @request
`,
		pgx.StrictNamedArgs{"issuer": issuer, "actor": actorID, "request": requestID}))
}
