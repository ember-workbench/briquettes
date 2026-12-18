package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/pgxtx"
)

func (db *Repository) createAssignment(ctx context.Context, tx pgx.Tx, itemID workitems.ID, team workitems.TeamAssignment) error {
	if err := db.createMember(ctx, tx, itemID, team.Foreman, true, ""); err != nil {
		return err
	}
	for _, expert := range team.Experts {
		if err := db.createMember(ctx, tx, itemID, expert.ID, false, expert.Description); err != nil {
			return err
		}
	}
	return nil
}

func (db *Repository) createMember(ctx context.Context, tx pgx.Tx, itemID workitems.ID, id string, foreman bool, description string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO work_item_experts (work_item_id, expert_id, is_foreman, description)
		VALUES (@item, @expert, @foreman, @description)`, pgx.StrictNamedArgs{
		"item": itemID, "expert": id, "foreman": foreman, "description": description,
	})
	return postgres.Classify(err)
}

// UpdateSession accepts the first conversation and retries with the same session ID.
func (db *Repository) UpdateSession(ctx context.Context, itemID workitems.ID, session, expertID string) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	result, err := tx.Exec(ctx, `
		UPDATE work_item_experts
		SET session_id = @session
		WHERE work_item_id = @item AND expert_id = @expert AND (session_id IS NULL OR session_id = @session)`, pgx.StrictNamedArgs{
		"session": session, "item": itemID, "expert": expertID,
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
	err = tx.QueryRow(ctx, `SELECT expert_id,coalesce(session_id,'') FROM work_item_experts
 WHERE work_item_id=@item AND expert_id=@expert AND NOT is_foreman`, pgx.StrictNamedArgs{"item": id, "expert": expert}).Scan(&target.ExpertID, &target.SessionID)
	return target, postgres.Classify(err)
}
