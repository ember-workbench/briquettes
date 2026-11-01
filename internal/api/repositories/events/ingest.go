package events

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/ember-workbench/briquettes/internal/events"
)

// Ingest validates and atomically stores an immutable batch, rejecting conflicting identities.
func (r *Repository) Ingest(ctx context.Context, records []events.Record) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		// Rollback is best-effort after commit or an earlier operation failure.
		_ = tx.Rollback(ctx)
	}()
	if err := ingest(ctx, tx, records); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit source records: %w", err)
	}
	return nil
}

func requireRun(ctx context.Context, tx pgx.Tx, id string) error {
	var exists bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM executions WHERE id=@execution_id)", pgx.StrictNamedArgs{"execution_id": id}).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	return events.ErrNotFound
}

func ingest(ctx context.Context, tx pgx.Tx, records []events.Record) error {
	for _, record := range records {
		if err := record.Validate(); err != nil {
			return err
		}
		canonical, err := encode(record)
		if err != nil {
			return err
		}
		digest := sha256.Sum256(canonical)
		if err := requireRun(ctx, tx, record.ExecutionID); err != nil {
			return err
		}
		if record.TemporalExecutionID != "" {
			execution := events.TemporalExecution{
				ID:               record.TemporalExecutionID,
				ExecutionID:      record.ExecutionID,
				State:            events.StateUnknown,
				CollectionStatus: events.CollectionCollecting,
			}
			if record.Temporal != nil {
				execution.Temporal = *record.Temporal
				execution.Temporal.ActivityID = ""
				execution.Temporal.Attempt = 0
				execution.Temporal.EventID = 0
			}
			body, err := encode(execution)
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, "INSERT INTO temporal_executions(id,execution_id,body) VALUES(@temporal_execution_id,@execution_id,@body) ON CONFLICT DO NOTHING", pgx.StrictNamedArgs{"temporal_execution_id": record.TemporalExecutionID, "execution_id": record.ExecutionID, "body": body}); err != nil {
				return err
			}
		}
		visitID, err := ensureCapturedVisit(ctx, tx, record.ExecutionID, record.Correlation)
		if err != nil {
			return err
		}
		var raw []byte
		if record.Body.Inline != nil {
			raw = *record.Body.Inline
		}
		metadata := record
		metadata.Body.Inline = nil
		envelope, err := encode(metadata)
		if err != nil {
			return err
		}
		command, err := tx.Exec(ctx, `INSERT INTO source_records(id,execution_id,temporal_execution_id,attempt_id,session_id,source,source_sequence,captured_at,envelope,body,content_digest,visit_id)
   VALUES(@id,@execution_id,@temporal_execution_id,@attempt_id,@session_id,@source,@source_sequence,@captured_at,@envelope,@body,@digest,@visit_id) ON CONFLICT(id) DO NOTHING`, pgx.StrictNamedArgs{
			"id":                    record.ID,
			"execution_id":          record.ExecutionID,
			"temporal_execution_id": record.TemporalExecutionID,
			"attempt_id":            record.AttemptID,
			"session_id":            record.SessionID,
			"source":                record.Source,
			"source_sequence":       record.Sequence,
			"captured_at":           record.CapturedAt,
			"envelope":              envelope,
			"body":                  raw,
			"digest":                digest[:],
			"visit_id":              visitReference(visitID),
		})
		if err != nil {
			return fmt.Errorf("insert source record: %w", err)
		}
		if command.RowsAffected() == 0 {
			var existing []byte
			if err := tx.QueryRow(ctx, "SELECT content_digest FROM source_records WHERE id=@id", pgx.StrictNamedArgs{"id": record.ID}).Scan(&existing); err != nil {
				return err
			}
			if !bytes.Equal(existing, digest[:]) {
				return fmt.Errorf("%w: record %s", events.ErrConflict, record.ID)
			}
			continue
		}
		if _, err := tx.Exec(ctx, "INSERT INTO source_processing(record_id) VALUES(@record_id)", pgx.StrictNamedArgs{"record_id": record.ID}); err != nil {
			return err
		}
	}
	return nil
}

// Record reads an original source record and its selected processing state for an execution.
func (r *Repository) Record(ctx context.Context, executionID, id string) (events.SourceDetail, error) {
	var detail events.SourceDetail
	var envelope, body []byte
	err := r.pool.QueryRow(ctx, `SELECT r.envelope,r.body,p.status,p.transform_version,p.generation,p.diagnostic,COALESCE(r.visit_id,'')
  FROM source_records r JOIN source_processing p ON p.record_id=r.id WHERE r.execution_id=@execution_id AND r.id=@id`, pgx.StrictNamedArgs{"execution_id": executionID, "id": id}).Scan(&envelope, &body, &detail.Processing.Status, &detail.Processing.TransformVersion, &detail.Processing.Generation, &detail.Processing.Diagnostic, &detail.VisitID)
	if err != nil {
		return detail, translate(err)
	}
	detail.Record, err = recordFrom(envelope, body)
	return detail, err
}
