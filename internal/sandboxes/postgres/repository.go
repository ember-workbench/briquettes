// Package postgres stores sandbox lifecycle state and worker checkpoints.
package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/internal/sandboxes"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/pgxtx"
)

// Repository stores sandbox reservations, lifecycle state and worker checkpoints.
type Repository struct {
	pool      *pgxpool.Pool
	namespace string
}

// NewRepository uses the shared pool and deployment namespace. The caller owns the pool lifetime.
func NewRepository(pool *pgxpool.Pool, namespace string) *Repository {
	return &Repository{pool: pool, namespace: namespace}
}

// GetPreparation reads the clone checkpoint and the frozen source repository.
func (db *Repository) GetPreparation(ctx context.Context, id workitems.ID) (sandboxes.Preparation, error) {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return sandboxes.Preparation{}, postgres.Classify(err)
	}
	var p sandboxes.Preparation
	err = conn.QueryRow(ctx, `
		SELECT s.status, s.template_name, t.archived_at IS NOT NULL OR t.namespace <> @namespace, coalesce(s.provider_id, ''),
		       s.clone_started, coalesce(s.clone_process_id, ''), s.expires_at,
		       w.base_branch, w.repository_id
		FROM work_item_sandboxes s
		JOIN work_items w ON w.id = s.work_item_id
		JOIN sandbox_templates t ON t.id=s.template_id
		WHERE s.work_item_id = @item`, pgx.StrictNamedArgs{"item": id, "namespace": db.namespace},
	).Scan(
		&p.Status, &p.Template, &p.TemplateArchived, &p.ID,
		&p.CloneStarted, &p.Process, &p.ExpiresAt, &p.BaseBranch, &p.RepositoryID,
	)
	return p, postgres.Classify(err)
}

// UpdateProvider retains late sandbox IDs for cleanup and reports whether cloning can start.
func (db *Repository) UpdateProvider(ctx context.Context, id workitems.ID, box sandboxes.RuntimeSandbox, ready bool) (bool, error) {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return false, postgres.Classify(err)
	}
	var preparing bool
	err = conn.QueryRow(ctx, `
		UPDATE work_item_sandboxes
		SET provider_id = coalesce(nullif(@provider, ''), provider_id),
		    expires_at = CASE WHEN @provider = '' THEN expires_at ELSE @expiry END,
		    clone_started = (@ready AND status = @preparing)
		WHERE work_item_id = @item
		RETURNING status = @preparing`, pgx.StrictNamedArgs{
		"item": id, "provider": box.ID, "expiry": box.ExpiresAt,
		"ready": ready, "preparing": sandboxes.StatusPreparing,
	}).Scan(&preparing)
	return preparing, postgres.Classify(err)
}

// UpdateCloneProcess records the clone ID and reports whether preparation is still active.
func (db *Repository) UpdateCloneProcess(ctx context.Context, id workitems.ID, process string) (bool, error) {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return false, postgres.Classify(err)
	}
	var preparing bool
	err = conn.QueryRow(ctx, `
		UPDATE work_item_sandboxes
		SET clone_process_id = @process
		WHERE work_item_id = @item
		RETURNING status = @preparing`, pgx.StrictNamedArgs{
		"item": id, "process": process, "preparing": sandboxes.StatusPreparing,
	}).Scan(&preparing)
	return preparing, postgres.Classify(err)
}

// UpdateDeletionDeadline keeps the first deadline across retries and returns the provider ID.
func (db *Repository) UpdateDeletionDeadline(ctx context.Context, id workitems.ID, deadline time.Time) (sandboxes.Deletion, error) {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return sandboxes.Deletion{}, postgres.Classify(err)
	}
	var d sandboxes.Deletion
	err = conn.QueryRow(ctx, `
		UPDATE work_item_sandboxes
		SET delete_deadline = coalesce(delete_deadline, @deadline)
		WHERE work_item_id = @item
		RETURNING status, coalesce(provider_id, ''), delete_deadline`, pgx.StrictNamedArgs{
		"item": id, "deadline": deadline,
	}).Scan(&d.Status, &d.ID, &d.DeleteDeadline)
	return d, postgres.Classify(err)
}

// UpdateDeletionStatus applies an outcome only while deletion is in progress.
func (db *Repository) UpdateDeletionStatus(ctx context.Context, id workitems.ID, s sandboxes.Summary) error {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	_, err = conn.Exec(ctx, `
		UPDATE work_item_sandboxes
		SET status = @status, error_message = @error
		WHERE work_item_id = @item AND status = @deleting`, pgx.StrictNamedArgs{
		"item": id, "status": s.Status, "error": s.Error, "deleting": sandboxes.StatusDeleting,
	})
	return postgres.Classify(err)
}

// Create freezes the configured template for a future sandbox request.
func (db *Repository) Create(ctx context.Context, itemID workitems.ID, template workitems.SandboxTemplateBinding) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO work_item_sandboxes (work_item_id, template_name, template_id)
		VALUES (@item, @template, @template_id)`, pgx.StrictNamedArgs{
		"item": itemID, "template": template.Name, "template_id": template.ID,
	})
	return postgres.Classify(err)
}

// UpdateStatus changes admission or readiness without overwriting worker checkpoints.
func (db *Repository) UpdateStatus(ctx context.Context, itemID workitems.ID, s sandboxes.Summary) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	_, err = tx.Exec(ctx, `
		UPDATE work_item_sandboxes
		SET status = @status, error_message = @error
		WHERE work_item_id = @item`, pgx.StrictNamedArgs{
		"item": itemID, "status": s.Status, "error": s.Error,
	})
	return postgres.Classify(err)
}

// GetStatus returns the saved lifecycle state and repository name.
func (db *Repository) GetStatus(ctx context.Context, id workitems.ID) (sandboxes.Summary, string, error) {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return sandboxes.Summary{}, "", postgres.Classify(err)
	}
	var state sandboxes.Summary
	var name string
	err = tx.QueryRow(ctx, `
		SELECT w.repository_name, coalesce(s.status, ''), s.expires_at, s.error_message
		FROM work_item_sandboxes s JOIN work_items w ON w.id = s.work_item_id
		WHERE w.id = @item`, pgx.StrictNamedArgs{"item": id}).Scan(&name, &state.Status, &state.ExpiresAt, &state.Error)
	return state, name, postgres.Classify(err)
}

// GetBySession joins only the caller's assigned conversation and live work item.
func (db *Repository) GetBySession(ctx context.Context, session string) (sandboxes.Binding, error) {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return sandboxes.Binding{}, postgres.Classify(err)
	}
	if !workitems.ValidSessionID(session) {
		return sandboxes.Binding{}, apperr.ErrInvalid
	}
	var b sandboxes.Binding
	member := workitems.Session{SessionID: session}
	err = conn.QueryRow(ctx, `
		SELECT e.expert_id, coalesce(s.provider_id, ''), s.status, s.expires_at, s.error_message
		FROM work_item_experts e
		JOIN work_items w ON w.id = e.work_item_id
		JOIN work_item_sandboxes s ON s.work_item_id = w.id
		WHERE e.session_id = @session AND w.closed_at IS NULL AND s.status IS NOT NULL`,
		pgx.StrictNamedArgs{"session": session}).Scan(&member.ExpertID, &b.SandboxID, &b.Status, &b.ExpiresAt, &b.Error)
	if errors.Is(err, pgx.ErrNoRows) {
		return sandboxes.Binding{}, apperr.ErrInvalid
	}
	if err != nil {
		return sandboxes.Binding{}, postgres.Classify(err)
	}
	actor, ok := actors.FromContext(ctx)
	if !ok || !member.Matches(actor.Agent) {
		return sandboxes.Binding{}, apperr.ErrInvalid
	}
	b.CheckoutPath = sandboxes.CheckoutPath
	return b, nil
}
