package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/pgxtx"
)

// Assign saves the resolved team in the reservation transaction.
func (db *Repository) Assign(ctx context.Context, itemID workitems.ID, team workitems.TeamAssignment) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	if err := createMember(ctx, tx, itemID, team.Foreman, true); err != nil {
		return err
	}
	for _, expert := range team.Experts {
		if err := createMember(ctx, tx, itemID, expert, false); err != nil {
			return err
		}
	}
	return nil
}

func createMember(ctx context.Context, tx pgx.Tx, itemID workitems.ID, member workitems.ExpertAssignment, foreman bool) error {
	_, err := tx.Exec(ctx, `
INSERT INTO work_item_experts (
    work_item_id,
    expert_id,
    agent_id,
    is_foreman,
    description
) VALUES (
    @item,
    @expert,
    @agent,
    @foreman,
    @description
)
`, pgx.StrictNamedArgs{
		"item":        itemID,
		"expert":      member.ID,
		"agent":       member.AgentID,
		"foreman":     foreman,
		"description": member.Description,
	})
	return postgres.Classify(err)
}

// UpdateSession stores the first verified conversation and its revision under the item lock.
func (db *Repository) UpdateSession(ctx context.Context, itemID workitems.ID, session workitems.Session) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	result, err := tx.Exec(ctx, `
UPDATE work_item_experts
SET
    session_id = @session,
    prepared_revision = @revision
WHERE work_item_id = @item
  AND expert_id = @expert
  AND agent_id = @agent
  AND session_id IS NULL
`, pgx.StrictNamedArgs{
		"session":  session.SessionID,
		"revision": session.PreparedRevision,
		"item":     itemID,
		"expert":   session.ExpertID,
		"agent":    session.AgentID,
	})
	if err == nil && result.RowsAffected() != 1 {
		return apperr.ErrInvalid
	}
	return postgres.Classify(err)
}

// GetExpert loads a delegate under the caller's work item lock.
func (db *Repository) GetExpert(ctx context.Context, id workitems.ID, expert string) (workitems.Session, error) {
	var target workitems.Session
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return target, postgres.Classify(err)
	}
	err = tx.QueryRow(ctx, `
SELECT
    expert_id,
    agent_id,
    coalesce(session_id, ''),
    coalesce(prepared_revision, '')
FROM work_item_experts
WHERE work_item_id = @item
  AND expert_id = @expert
  AND NOT is_foreman
`, pgx.StrictNamedArgs{"item": id, "expert": expert}).Scan(&target.ExpertID, &target.AgentID, &target.SessionID, &target.PreparedRevision)
	return target, postgres.Classify(err)
}
