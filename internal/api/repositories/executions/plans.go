package executions

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ember-workbench/briquettes/internal/api/repositories/internal/publication"
	"github.com/ember-workbench/briquettes/internal/events"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/plans"
)

// SavePlanAndExecution commits preparation before any external execution starts.
// A concurrent duplicate returns the winning submission and rolls back its plan.
func (r *Repository) SavePlanAndExecution(ctx context.Context, plan plans.Plan, snapshot executionmodel.Snapshot, timeout time.Duration) (executionmodel.SavedExecution, error) {
	var result executionmodel.SavedExecution
	inputs, err := json.Marshal(plan.Inputs)
	if err != nil {
		return result, fmt.Errorf("encode plan inputs: %w", err)
	}
	if plan.Inputs == nil {
		inputs = []byte("{}")
	}
	frozen, err := json.Marshal(snapshot)
	if err != nil {
		return result, fmt.Errorf("encode run snapshot: %w", err)
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return result, err
	}
	defer func() {
		// Rollback is best-effort after commit or an earlier operation failure.
		_ = tx.Rollback(ctx)
	}()
	_, err = tx.Exec(ctx, `INSERT INTO plans(id,repository,workflow,inputs)
        VALUES(@id,@repository,@workflow,@inputs)`, pgx.StrictNamedArgs{
		"id": plan.ID, "repository": plan.RepositoryID, "workflow": plan.Workflow, "inputs": inputs,
	})
	if err != nil {
		return result, fmt.Errorf("save plan: %w", err)
	}
	cursor, err := publication.NextCursor(ctx, tx)
	if err != nil {
		return result, err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO executions(id,plan_id,repository,workflow,state,recorded_cursor,accepted_snapshot,execution_timeout_ns)
        VALUES(@id,@plan_id,@repository,@workflow,@state,@cursor,@snapshot,@timeout)
        ON CONFLICT(id) DO NOTHING`, pgx.StrictNamedArgs{
		"id": snapshot.ExecutionID, "plan_id": plan.ID, "repository": plan.RepositoryID, "workflow": plan.Workflow,
		"state": events.StateQueued, "cursor": cursor, "snapshot": frozen, "timeout": int64(timeout),
	})
	if err != nil {
		return result, fmt.Errorf("save run: %w", err)
	}
	if tag.RowsAffected() == 0 {
		if err := tx.Rollback(ctx); err != nil {
			return result, err
		}
		return r.Submission(ctx, snapshot.ExecutionID)
	}
	if err := tx.Commit(ctx); err != nil {
		return result, fmt.Errorf("commit plan and run: %w", err)
	}
	return r.Submission(ctx, snapshot.ExecutionID)
}

// Submission loads a saved plan, frozen snapshot and Temporal-start confirmation.
func (r *Repository) Submission(ctx context.Context, executionID string) (executionmodel.SavedExecution, error) {
	var result executionmodel.SavedExecution
	var inputs, snapshot []byte
	var timeout int64
	err := r.pool.QueryRow(ctx, `SELECT p.id,p.repository,p.workflow,p.inputs,r.accepted_snapshot,
        r.execution_timeout_ns,r.start_confirmed_at IS NOT NULL FROM executions r JOIN plans p ON p.id=r.plan_id
        WHERE r.id=@id`, pgx.StrictNamedArgs{"id": executionID}).Scan(
		&result.Plan.ID, &result.Plan.RepositoryID, &result.Plan.Workflow, &inputs, &snapshot, &timeout, &result.Confirmed)
	if err != nil {
		return result, translate(err)
	}
	if err := json.Unmarshal(inputs, &result.Plan.Inputs); err != nil {
		return result, fmt.Errorf("decode plan inputs: %w", err)
	}
	if err := json.Unmarshal(snapshot, &result.Snapshot); err != nil {
		return result, fmt.Errorf("decode run snapshot: %w", err)
	}
	result.Timeout = time.Duration(timeout)
	return result, nil
}

// ConfirmStart marks a persisted execution as successfully started in Temporal.
func (r *Repository) ConfirmStart(ctx context.Context, executionID string) error {
	tag, err := r.pool.Exec(ctx, `UPDATE executions SET start_confirmed_at=COALESCE(start_confirmed_at,clock_timestamp())
        WHERE id=@id`, pgx.StrictNamedArgs{"id": executionID})
	if err != nil {
		return fmt.Errorf("confirm run start: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return events.ErrNotFound
	}
	return nil
}
