package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/ember-workbench/briquettes/internal/history"
)

func (r *Repository) Ingest(ctx context.Context, records []history.Record) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := ingest(ctx, tx, records); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit source records: %w", err)
	}
	return nil
}

func ensureJob(ctx context.Context, tx pgx.Tx, id string) error {
	var exists bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM jobs WHERE id=@job_id)", pgx.StrictNamedArgs{"job_id": id}).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	cursor, err := nextCursor(ctx, tx)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "INSERT INTO jobs(id,recorded_cursor) VALUES(@job_id,@cursor) ON CONFLICT DO NOTHING", pgx.StrictNamedArgs{"job_id": id, "cursor": cursor})
	return err
}

func ingest(ctx context.Context, tx pgx.Tx, records []history.Record) error {
	for _, record := range records {
		if err := record.Validate(); err != nil {
			return err
		}
		canonical, err := encode(record)
		if err != nil {
			return err
		}
		digest := sha256.Sum256(canonical)
		if err := ensureJob(ctx, tx, record.JobID); err != nil {
			return err
		}
		if record.ExecutionID != "" {
			execution := history.Execution{
				ID:               record.ExecutionID,
				JobID:            record.JobID,
				State:            history.StateUnknown,
				CollectionStatus: history.CollectionCollecting,
			}
			if record.Provider != nil {
				execution.Provider = *record.Provider
				execution.Provider.ActivityID = ""
				execution.Provider.Attempt = 0
				execution.Provider.EventID = 0
			}
			body, err := encode(execution)
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, "INSERT INTO executions(id,job_id,body) VALUES(@execution_id,@job_id,@body) ON CONFLICT DO NOTHING", pgx.StrictNamedArgs{"execution_id": record.ExecutionID, "job_id": record.JobID, "body": body}); err != nil {
				return err
			}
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
		command, err := tx.Exec(ctx, `INSERT INTO source_records(id,job_id,execution_id,attempt_id,session_id,source,source_sequence,captured_at,envelope,body,content_digest)
   VALUES(@id,@job_id,@execution_id,@attempt_id,@session_id,@source,@source_sequence,@captured_at,@envelope,@body,@digest) ON CONFLICT(id) DO NOTHING`, pgx.StrictNamedArgs{
			"id":              record.ID,
			"job_id":          record.JobID,
			"execution_id":    record.ExecutionID,
			"attempt_id":      record.AttemptID,
			"session_id":      record.SessionID,
			"source":          record.Source,
			"source_sequence": record.Sequence,
			"captured_at":     record.CapturedAt,
			"envelope":        envelope,
			"body":            raw,
			"digest":          digest[:],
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
				return fmt.Errorf("%w: record %s", history.ErrConflict, record.ID)
			}
			continue
		}
		if _, err := tx.Exec(ctx, "INSERT INTO source_processing(record_id) VALUES(@record_id)", pgx.StrictNamedArgs{"record_id": record.ID}); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) Record(ctx context.Context, jobID, id string) (history.SourceDetail, error) {
	var detail history.SourceDetail
	var envelope, body []byte
	err := r.pool.QueryRow(ctx, `SELECT r.envelope,r.body,p.status,p.transform_version,p.generation,p.diagnostic
  FROM source_records r JOIN source_processing p ON p.record_id=r.id WHERE r.job_id=@job_id AND r.id=@id`, pgx.StrictNamedArgs{"job_id": jobID, "id": id}).Scan(&envelope, &body, &detail.Processing.Status, &detail.Processing.TransformVersion, &detail.Processing.Generation, &detail.Processing.Diagnostic)
	if err != nil {
		return detail, translate(err)
	}
	detail.Record, err = recordFrom(envelope, body)
	return detail, err
}
