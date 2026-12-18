// Package postgres stores delegations, dispatch checkpoints and response events.
package postgres

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/delegations"
	"github.com/ember-workbench/briquettes/internal/jobs"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/pgxtx"
)

// Repository persists expert messages, delivery outcomes and response events.
type Repository struct{ pool *pgxpool.Pool }

// NewRepository uses the shared pool. The caller owns its lifetime.
func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

// GetDispatch checks delivery order and resolves this message's target.
func (db *Repository) GetDispatch(ctx context.Context, d jobs.Dispatch) (delegations.PendingDispatch, error) {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return delegations.PendingDispatch{}, postgres.Classify(err)
	}
	var p delegations.PendingDispatch
	err = conn.QueryRow(ctx, `
		SELECT q.position = q.first_position, q.sending, w.closed_at IS NULL,
		       coalesce(e.session_id, ''), coalesce(q.provider_task_id, '')
		FROM (
		 SELECT d.message_id, d.delegation_id, d.sending, d.position,
		        t.work_item_id, t.expert_id, t.provider_task_id,
		        min(d.position) OVER () AS first_position
		 FROM delegation_dispatches d
		 JOIN delegations t ON t.id = d.delegation_id
		 WHERE t.work_item_id = @item
		) q
		JOIN work_items w ON w.id = q.work_item_id
		JOIN work_item_experts e USING (work_item_id, expert_id)
		WHERE q.delegation_id = @delegation AND q.message_id = @message AND q.expert_id = @expert AND NOT e.is_foreman`,
		pgx.StrictNamedArgs{"item": d.ItemID, "delegation": d.DelegationID, "message": d.MessageID, "expert": d.ExpertID},
	).Scan(&p.Next, &p.Sending, &p.Open, &p.Session, &p.ProviderID)
	return p, postgres.Classify(err)
}

// GetDelegation reads one delegation and its assigned conversation within a work item.
func (db *Repository) GetDelegation(ctx context.Context, itemID workitems.ID, delegationID delegations.ID) (delegations.Delegation, error) {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return delegations.Delegation{}, postgres.Classify(err)
	}
	var t delegations.Delegation
	err = conn.QueryRow(ctx, `
		SELECT t.expert_id, t.dispatch_status, t.error_message,
		       coalesce(t.provider_task_id, ''), coalesce(e.session_id, '')
		FROM delegations t
		JOIN work_item_experts e USING (work_item_id, expert_id)
		WHERE t.work_item_id = @item AND t.id = @delegation`,
		pgx.StrictNamedArgs{"item": itemID, "delegation": delegationID},
	).Scan(&t.ExpertID, &t.Status, &t.Error, &t.ProviderID, &t.SessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, apperr.ErrInvalid
	}
	if err != nil {
		return t, postgres.Classify(err)
	}
	return t, nil
}

// CreateDelegation accepts only delegates assigned to this work item.
func (db *Repository) CreateDelegation(ctx context.Context, itemID workitems.ID, delegationID delegations.ID, expertID string) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	result, err := tx.Exec(ctx, `
		INSERT INTO delegations (id, work_item_id, expert_id, dispatch_status)
		SELECT @delegation, work_item_id, expert_id, @pending FROM work_item_experts
		WHERE work_item_id = @item AND expert_id = @expert AND NOT is_foreman`, pgx.StrictNamedArgs{
		"delegation": delegationID, "item": itemID, "expert": expertID, "pending": delegations.StatusPending,
	})
	if err != nil {
		return postgres.Classify(err)
	}
	if result.RowsAffected() == 0 {
		return apperr.ErrInvalid
	}
	return nil
}

// CreateDispatch records a pending message for the specified delegation.
func (db *Repository) CreateDispatch(ctx context.Context, itemID workitems.ID, delegationID delegations.ID, messageID, expertID string) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	result, err := tx.Exec(ctx, `
		INSERT INTO delegation_dispatches (message_id, delegation_id)
		SELECT @message, id FROM delegations
		WHERE id = @delegation AND work_item_id = @item AND expert_id = @expert`, pgx.StrictNamedArgs{
		"message": messageID, "delegation": delegationID, "item": itemID, "expert": expertID,
	})
	if err == nil && result.RowsAffected() == 0 {
		return apperr.ErrInvalid
	}
	return postgres.Classify(err)
}

// UpdateDispatchSending guards against repeating an unconfirmed provider call.
func (db *Repository) UpdateDispatchSending(ctx context.Context, itemID workitems.ID, delegationID delegations.ID, messageID string, sending bool) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	result, err := tx.Exec(ctx, `
		UPDATE delegation_dispatches d SET sending = @sending
		FROM delegations t
		WHERE t.work_item_id = @item AND t.id = d.delegation_id AND d.delegation_id = @delegation
		  AND d.message_id = @message AND d.sending <> @sending`, pgx.StrictNamedArgs{
		"item": itemID, "delegation": delegationID, "message": messageID, "sending": sending,
	})
	if err == nil && result.RowsAffected() != 1 {
		return fmt.Errorf("expert dispatch %q could not transition to sending=%t", messageID, sending)
	}
	return postgres.Classify(err)
}

// DeleteDispatch reports whether this attempt removed a pending message.
func (db *Repository) DeleteDispatch(ctx context.Context, itemID workitems.ID, delegationID delegations.ID, messageID string) (bool, error) {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return false, postgres.Classify(err)
	}
	result, err := tx.Exec(ctx, `
		DELETE FROM delegation_dispatches d USING delegations t
		WHERE t.work_item_id = @item AND t.id = d.delegation_id AND d.delegation_id = @delegation
		  AND d.message_id = @message`, pgx.StrictNamedArgs{
		"item": itemID, "delegation": delegationID, "message": messageID,
	})
	return result.RowsAffected() != 0, postgres.Classify(err)
}

// UpdateDelegationStatus stores the first delivery outcome and provider reference.
func (db *Repository) UpdateDelegationStatus(ctx context.Context, itemID workitems.ID, delegationID delegations.ID, t delegations.Delegation) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	_, err = tx.Exec(ctx, `
		UPDATE delegations
		SET dispatch_status = @status, error_message = @error, provider_task_id = nullif(@provider, '')
		WHERE work_item_id = @item AND id = @delegation`, pgx.StrictNamedArgs{
		"item": itemID, "delegation": delegationID, "status": t.Status, "error": t.Error, "provider": t.ProviderID,
	})
	return postgres.Classify(err)
}

// RecordExpertResponseEvent returns an empty ID for a duplicate or unrelated delegation.
func (db *Repository) RecordExpertResponseEvent(ctx context.Context, itemID workitems.ID, e delegations.ExpertResponseEvent) (delegations.EventID, error) {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return "", postgres.Classify(err)
	}
	hash := sha256.Sum256(e.Payload)
	var id delegations.EventID
	err = tx.QueryRow(ctx, `
		INSERT INTO delegation_response_events (delegation_id, event_hash, payload)
		SELECT id, @hash, @payload FROM delegations
		WHERE work_item_id = @item AND id = @delegation
		ON CONFLICT (delegation_id, event_hash) DO NOTHING
		RETURNING id::text`, pgx.StrictNamedArgs{"item": itemID, "delegation": e.DelegationID, "hash": hash[:], "payload": e.Payload}).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, postgres.Classify(err)
}

// GetExpertResponseEvent loads the original JSON content and its delegation scope.
func (db *Repository) GetExpertResponseEvent(ctx context.Context, id delegations.EventID) (delegations.StoredExpertResponseEvent, error) {
	var e delegations.StoredExpertResponseEvent
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return e, postgres.Classify(err)
	}
	err = conn.QueryRow(ctx, `
		SELECT d.work_item_id, e.delegation_id, e.payload
		FROM delegation_response_events e JOIN delegations d ON d.id = e.delegation_id
		WHERE e.id = @event::text::uuid`, pgx.StrictNamedArgs{"event": id}).Scan(&e.WorkItemID, &e.DelegationID, &e.Payload)
	return e, postgres.Classify(err)
}

// MarkExpertResponseEventProcessed guards notification scheduling in the caller's transaction.
func (db *Repository) MarkExpertResponseEventProcessed(ctx context.Context, id delegations.EventID) (bool, error) {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return false, postgres.Classify(err)
	}
	result, err := tx.Exec(ctx, `
		UPDATE delegation_response_events SET processed_at = clock_timestamp()
		WHERE id = @event::text::uuid AND processed_at IS NULL`, pgx.StrictNamedArgs{"event": id})
	return result.RowsAffected() == 1, postgres.Classify(err)
}
