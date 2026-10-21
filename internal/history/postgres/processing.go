package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/ember-workbench/briquettes/internal/history"
)

func (r *Repository) Pending(ctx context.Context) (history.SourceDetail, error) {
	var detail history.SourceDetail
	var envelope, body []byte
	err := r.pool.QueryRow(ctx, `SELECT r.envelope,r.body,p.status,p.transform_version,p.generation,p.diagnostic
  FROM source_records r JOIN source_processing p ON p.record_id=r.id
  WHERE p.status=@status ORDER BY r.received_at,r.id LIMIT 1`, pgx.StrictNamedArgs{"status": history.ProcessingPending}).Scan(&envelope, &body, &detail.Processing.Status, &detail.Processing.TransformVersion, &detail.Processing.Generation, &detail.Processing.Diagnostic)
	if err != nil {
		return detail, translate(err)
	}
	detail.Record, err = recordFrom(envelope, body)
	return detail, err
}

// Publish atomically replaces the selected generation and projections. The
// publication row is locked until commit, so no later cursor can become visible
// before these events. A failed reprocessing attempt retains its prior selection.
func (r *Repository) Publish(ctx context.Context, id string, expectedGeneration, version int, status, diagnostic string, result history.TransformResult) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var generation int
	var envelope, raw []byte
	var receivedAt time.Time
	err = tx.QueryRow(ctx, `SELECT p.generation,r.envelope,r.body,r.received_at
  FROM source_processing p JOIN source_records r ON r.id=p.record_id WHERE p.record_id=@id FOR UPDATE OF p`, pgx.StrictNamedArgs{"id": id}).Scan(&generation, &envelope, &raw, &receivedAt)
	if err != nil {
		return translate(err)
	}
	if generation != expectedGeneration {
		return fmt.Errorf("%w: processing generation changed", history.ErrConflict)
	}
	record, err := recordFrom(envelope, raw)
	if err != nil {
		return err
	}
	generation++
	if status == history.ProcessingProcessed {
		for ordinal, event := range result.Events {
			cursor, err := nextCursor(ctx, tx)
			if err != nil {
				return err
			}
			event.Correlation = record.Correlation
			event.Cursor = strconv.FormatInt(cursor, 10)
			event.ID = history.EventID(id, ordinal)
			event.Generation = generation
			event.TransformVersion = version
			event.SourceRecordID = id
			event.SourceSequence = record.Sequence
			event.Source = record.Source
			event.ReceivedAt = receivedAt
			if event.OccurredAt == nil {
				at := record.CapturedAt
				event.OccurredAt = &at
			}
			body, err := encode(event)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO execution_events(cursor,record_id,generation,ordinal,job_id,session_id,attempt_id,source,event_type,raw_output,body)
    VALUES(@cursor,@record_id,@generation,@ordinal,@job_id,@session_id,@attempt_id,@source,@event_type,@raw_output,@body)`, pgx.StrictNamedArgs{
				"cursor":     cursor,
				"record_id":  id,
				"generation": generation,
				"ordinal":    ordinal,
				"job_id":     record.JobID,
				"session_id": record.SessionID,
				"attempt_id": record.AttemptID,
				"source":     record.Source,
				"event_type": event.Type,
				"raw_output": event.RawOutput,
				"body":       body,
			})
			if err != nil {
				return fmt.Errorf("publish normalized event: %w", err)
			}
		}
		if err := saveProjection(ctx, tx, record.JobID, result.Projection); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE source_processing SET generation=@generation,transform_version=@version,status=@status,diagnostic=@diagnostic,
  selected_generation=CASE WHEN @status=@processed THEN @generation ELSE selected_generation END WHERE record_id=@id`, pgx.StrictNamedArgs{
		"generation": generation,
		"version":    version,
		"status":     status,
		"diagnostic": diagnostic,
		"processed":  history.ProcessingProcessed,
		"id":         id,
	})
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func saveProjection(ctx context.Context, tx pgx.Tx, jobID string, p history.Projection) error {
	if j := p.Job; j != nil {
		_, err := tx.Exec(ctx, `UPDATE jobs SET repository=@repository,workflow=@workflow,state=@state,accepted_snapshot=COALESCE(accepted_snapshot,@snapshot) WHERE id=@id`, pgx.StrictNamedArgs{
			"repository": j.Repository,
			"workflow":   j.Workflow,
			"state":      j.State,
			"snapshot":   j.AcceptedSnapshot,
			"id":         jobID,
		})
		if err != nil {
			return err
		}
	}
	updates := []struct {
		query, id string
		value     any
	}{}
	if p.Execution != nil {
		updates = append(updates, struct {
			query, id string
			value     any
		}{`INSERT INTO executions(id,job_id,body) VALUES(@id,@job_id,@body) ON CONFLICT(id) DO UPDATE SET body=EXCLUDED.body`, p.Execution.ID, p.Execution})
	}
	if p.Visit != nil {
		key := p.Visit.ExecutionID + ":" + p.Visit.StepID + ":" + strconv.Itoa(p.Visit.Visit)
		updates = append(updates, struct {
			query, id string
			value     any
		}{`INSERT INTO step_visits(id,job_id,body) VALUES(@id,@job_id,@body) ON CONFLICT(id) DO UPDATE SET body=EXCLUDED.body`, key, p.Visit})
	}
	if p.Attempt != nil {
		updates = append(updates, struct {
			query, id string
			value     any
		}{`INSERT INTO activity_attempts(id,job_id,body) VALUES(@id,@job_id,@body) ON CONFLICT(id) DO UPDATE SET body=EXCLUDED.body`, p.Attempt.ID, p.Attempt})
	}
	if p.Session != nil {
		updates = append(updates, struct {
			query, id string
			value     any
		}{`INSERT INTO agent_sessions(id,job_id,body) VALUES(@id,@job_id,@body) ON CONFLICT(id) DO UPDATE SET body=EXCLUDED.body`, p.Session.ID, p.Session})
	}
	for _, update := range updates {
		body, err := encode(update.value)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, update.query, pgx.StrictNamedArgs{"id": update.id, "job_id": jobID, "body": body}); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) Reprocess(ctx context.Context, id string) error {
	_, err := r.pool.Exec(ctx, `UPDATE source_processing SET status=@status,diagnostic='' WHERE @id='' OR record_id=@id`, pgx.StrictNamedArgs{"status": history.ProcessingPending, "id": id})
	return err
}

// SessionEvents streams selected semantic records for summary reduction without
// reading raw terminal output into memory. The replaced source is excluded.
func (r *Repository) SessionEvents(ctx context.Context, sessionID, excludeID string, consume func(int64, history.Event) error) error {
	rows, err := r.pool.Query(ctx, `SELECT r.source_sequence,e.body FROM execution_events e JOIN source_processing p ON p.record_id=e.record_id AND p.selected_generation=e.generation
  JOIN source_records r ON r.id=e.record_id WHERE e.session_id=@session_id AND e.record_id<>@exclude AND NOT e.raw_output
  ORDER BY r.source_sequence,e.ordinal`, pgx.StrictNamedArgs{"session_id": sessionID, "exclude": excludeID})
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var body []byte
		var sequence int64
		if err := rows.Scan(&sequence, &body); err != nil {
			return err
		}
		var event history.Event
		if err := json.Unmarshal(body, &event); err != nil {
			return err
		}
		if err := consume(sequence, event); err != nil {
			return err
		}
	}
	return rows.Err()
}
