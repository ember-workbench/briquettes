package events

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ember-workbench/briquettes/internal/events"
)

// CaptureStart returns the persistent lower bound for Temporal execution discovery.
func (r *Repository) CaptureStart(ctx context.Context) (time.Time, error) {
	if _, err := r.pool.Exec(ctx, "INSERT INTO temporal_collection_state(singleton) VALUES(true) ON CONFLICT DO NOTHING"); err != nil {
		return time.Time{}, err
	}
	var start time.Time
	err := r.pool.QueryRow(ctx, "SELECT capture_start FROM temporal_collection_state WHERE singleton").Scan(&start)
	return start, err
}

// TrackExecution atomically records a Temporal instance and initializes its collection checkpoint.
func (r *Repository) TrackExecution(ctx context.Context, execution events.TemporalExecution) error {
	if execution.ID != events.TemporalExecutionID(execution.Temporal.Namespace, execution.ExecutionID, execution.Temporal.RunID) {
		return events.ErrInvalid
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		// Rollback is best-effort after commit or an earlier operation failure.
		_ = tx.Rollback(ctx)
	}()
	if err := requireRun(ctx, tx, execution.ExecutionID); err != nil {
		return err
	}
	body, err := encode(execution)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO temporal_executions(id,execution_id,body) VALUES(@id,@execution_id,@body) ON CONFLICT DO NOTHING`, pgx.StrictNamedArgs{"id": execution.ID, "execution_id": execution.ExecutionID, "body": body})
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO temporal_collections(temporal_execution_id,execution_id,namespace,temporal_run_id,state) VALUES(@id,@execution_id,@namespace,@temporal_run_id,@state) ON CONFLICT DO NOTHING`, pgx.StrictNamedArgs{
		"id":              execution.ID,
		"execution_id":    execution.ExecutionID,
		"namespace":       execution.Temporal.Namespace,
		"temporal_run_id": execution.Temporal.RunID,
		"state":           events.CollectionCollecting,
	})
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Collections reads collecting checkpoints while excluding instances already being collected.
func (r *Repository) Collections(ctx context.Context, exclude []string, limit int) ([]events.CollectionCheckpoint, error) {
	if exclude == nil {
		exclude = []string{}
	}
	rows, err := r.pool.Query(ctx, `SELECT temporal_execution_id,execution_id,namespace,temporal_run_id,last_event_id,next_page,state,collection_error FROM temporal_collections
 WHERE state=@state AND NOT(temporal_execution_id=ANY(@excluded)) ORDER BY updated_at,temporal_execution_id LIMIT @limit`, pgx.StrictNamedArgs{"state": events.CollectionCollecting, "excluded": exclude, "limit": limit})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []events.CollectionCheckpoint
	for rows.Next() {
		var c events.CollectionCheckpoint
		if err := rows.Scan(&c.TemporalExecutionID, &c.ExecutionID, &c.Namespace, &c.TemporalRunID, &c.LastEventID, &c.NextPage, &c.Status, &c.Diagnostic); err != nil {
			return nil, err
		}
		result = append(result, c)
	}
	return result, rows.Err()
}

// CommitCollection atomically ingests a page and advances its checkpoint if the expected position matches.
func (r *Repository) CommitCollection(ctx context.Context, expectedLastID int64, checkpoint events.CollectionCheckpoint, records []events.Record) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		// Rollback is best-effort after commit or an earlier operation failure.
		_ = tx.Rollback(ctx)
	}()
	var lastID int64
	err = tx.QueryRow(ctx, "SELECT last_event_id FROM temporal_collections WHERE temporal_execution_id=@id FOR UPDATE", pgx.StrictNamedArgs{"id": checkpoint.TemporalExecutionID}).Scan(&lastID)
	if err != nil {
		return translate(err)
	}
	if lastID != expectedLastID {
		return fmt.Errorf("%w: collection checkpoint advanced", events.ErrConflict)
	}
	if checkpoint.LastEventID < lastID {
		return fmt.Errorf("%w: collection checkpoint regressed", events.ErrInvalid)
	}
	for _, record := range records {
		if record.ExecutionID != checkpoint.ExecutionID || record.TemporalExecutionID != checkpoint.TemporalExecutionID {
			return events.ErrInvalid
		}
	}
	if err := ingest(ctx, tx, records); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE temporal_collections SET last_event_id=@last_id,next_page=@next_page,state=@state,collection_error=@diagnostic,updated_at=clock_timestamp() WHERE temporal_execution_id=@id`, pgx.StrictNamedArgs{
		"last_id":    checkpoint.LastEventID,
		"next_page":  checkpoint.NextPage,
		"state":      checkpoint.Status,
		"diagnostic": checkpoint.Diagnostic,
		"id":         checkpoint.TemporalExecutionID,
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
	_, err = tx.Exec(ctx, "UPDATE temporal_executions SET body=body || @patch::jsonb WHERE id=@id", pgx.StrictNamedArgs{"patch": body, "id": checkpoint.TemporalExecutionID})
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
