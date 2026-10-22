package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/ember-workbench/briquettes/internal/history"
)

func (r *Repository) CaptureStart(ctx context.Context) (time.Time, error) {
	if _, err := r.pool.Exec(ctx, "INSERT INTO collector_state(singleton) VALUES(true) ON CONFLICT DO NOTHING"); err != nil {
		return time.Time{}, err
	}
	var start time.Time
	err := r.pool.QueryRow(ctx, "SELECT capture_start FROM collector_state WHERE singleton").Scan(&start)
	return start, err
}

func (r *Repository) TrackExecution(ctx context.Context, execution history.Execution) error {
	if execution.ID != history.ExecutionID(execution.Provider.Namespace, execution.JobID, execution.Provider.RunID) {
		return history.ErrInvalid
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := ensureJob(ctx, tx, execution.JobID); err != nil {
		return err
	}
	body, err := encode(execution)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO executions(id,job_id,body) VALUES(@id,@job_id,@body) ON CONFLICT DO NOTHING`, pgx.StrictNamedArgs{"id": execution.ID, "job_id": execution.JobID, "body": body})
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO collector_executions(execution_id,job_id,namespace,run_id,state) VALUES(@id,@job_id,@namespace,@run_id,@state) ON CONFLICT DO NOTHING`, pgx.StrictNamedArgs{
		"id":        execution.ID,
		"job_id":    execution.JobID,
		"namespace": execution.Provider.Namespace,
		"run_id":    execution.Provider.RunID,
		"state":     history.CollectionCollecting,
	})
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *Repository) Collections(ctx context.Context, exclude []string, limit int) ([]history.CollectionCheckpoint, error) {
	if exclude == nil {
		exclude = []string{}
	}
	rows, err := r.pool.Query(ctx, `SELECT execution_id,job_id,namespace,run_id,last_event_id,next_page,state,collection_error FROM collector_executions
 WHERE state=@state AND NOT(execution_id=ANY(@excluded)) ORDER BY updated_at,execution_id LIMIT @limit`, pgx.StrictNamedArgs{"state": history.CollectionCollecting, "excluded": exclude, "limit": limit})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []history.CollectionCheckpoint
	for rows.Next() {
		var c history.CollectionCheckpoint
		if err := rows.Scan(&c.ExecutionID, &c.JobID, &c.Namespace, &c.RunID, &c.LastEventID, &c.NextPage, &c.Status, &c.Diagnostic); err != nil {
			return nil, err
		}
		result = append(result, c)
	}
	return result, rows.Err()
}

func (r *Repository) CommitCollection(ctx context.Context, expectedLastID int64, checkpoint history.CollectionCheckpoint, records []history.Record) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var lastID int64
	err = tx.QueryRow(ctx, "SELECT last_event_id FROM collector_executions WHERE execution_id=@id FOR UPDATE", pgx.StrictNamedArgs{"id": checkpoint.ExecutionID}).Scan(&lastID)
	if err != nil {
		return translate(err)
	}
	if lastID != expectedLastID {
		return fmt.Errorf("%w: collection checkpoint advanced", history.ErrConflict)
	}
	if checkpoint.LastEventID < lastID {
		return fmt.Errorf("%w: collection checkpoint regressed", history.ErrInvalid)
	}
	for _, record := range records {
		if record.JobID != checkpoint.JobID || record.ExecutionID != checkpoint.ExecutionID {
			return history.ErrInvalid
		}
	}
	if err := ingest(ctx, tx, records); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE collector_executions SET last_event_id=@last_id,next_page=@next_page,state=@state,collection_error=@diagnostic,updated_at=clock_timestamp() WHERE execution_id=@id`, pgx.StrictNamedArgs{
		"last_id":    checkpoint.LastEventID,
		"next_page":  checkpoint.NextPage,
		"state":      checkpoint.Status,
		"diagnostic": checkpoint.Diagnostic,
		"id":         checkpoint.ExecutionID,
	})
	if err != nil {
		return err
	}
	patch := map[string]any{"collection_status": checkpoint.Status, "collection_error": checkpoint.Diagnostic}
	if checkpoint.PendingActivities != nil {
		patch["pending_activities"] = checkpoint.PendingActivities
	}
	body, err := encode(patch)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "UPDATE executions SET body=body || @patch::jsonb WHERE id=@id", pgx.StrictNamedArgs{"patch": body, "id": checkpoint.ExecutionID})
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
