package events

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ember-workbench/briquettes/internal/api/repositories/internal/publication"
	"github.com/ember-workbench/briquettes/internal/events"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

// Pending reads retained originals awaiting interpretation.
func (r *Repository) Pending(ctx context.Context) (events.SourceDetail, error) {
	var detail events.SourceDetail
	var envelope, body []byte
	err := r.pool.QueryRow(ctx, `SELECT r.envelope,r.body,p.status,p.transform_version,p.generation,p.diagnostic
  FROM source_records r JOIN source_processing p ON p.record_id=r.id
  WHERE p.status=@status ORDER BY r.received_at,r.id LIMIT 1`, pgx.StrictNamedArgs{"status": events.ProcessingPending}).Scan(&envelope, &body, &detail.Processing.Status, &detail.Processing.TransformVersion, &detail.Processing.Generation, &detail.Processing.Diagnostic)
	if err != nil {
		return detail, translate(err)
	}
	detail.Record, err = recordFrom(envelope, body)
	return detail, err
}

// Publish atomically replaces the selected generation and projections. The
// publication row is locked until commit, so no later cursor can become visible
// before these events. A failed reprocessing attempt retains its prior selection.
func (r *Repository) Publish(ctx context.Context, id string, expectedGeneration, version int, status, diagnostic string, result events.TransformResult) error {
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
		return fmt.Errorf("%w: processing generation changed", events.ErrConflict)
	}
	record, err := recordFrom(envelope, raw)
	if err != nil {
		return err
	}
	generation++
	if status == events.ProcessingProcessed {
		for ordinal, event := range result.Events {
			cursor, err := publication.NextCursor(ctx, tx)
			if err != nil {
				return err
			}
			event = events.BindPublication(record, event, generation, version, ordinal, cursor, receivedAt)
			body, err := encode(event)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO execution_events(cursor,record_id,generation,ordinal,execution_id,session_id,attempt_id,source,event_type,raw_output,body)
    VALUES(@cursor,@record_id,@generation,@ordinal,@execution_id,@session_id,@attempt_id,@source,@event_type,@raw_output,@body)`, pgx.StrictNamedArgs{
				"cursor":       cursor,
				"record_id":    id,
				"generation":   generation,
				"ordinal":      ordinal,
				"execution_id": record.ExecutionID,
				"session_id":   record.SessionID,
				"attempt_id":   event.AttemptID,
				"source":       record.Source,
				"event_type":   event.Type,
				"raw_output":   event.RawOutput,
				"body":         body,
			})
			if err != nil {
				return fmt.Errorf("publish normalized event: %w", err)
			}
		}
		if err := saveProjection(ctx, tx, record.ExecutionID, result.Projection); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE source_processing SET generation=@generation,transform_version=@version,status=@status,diagnostic=@diagnostic,
  selected_generation=CASE WHEN @status=@processed THEN @generation ELSE selected_generation END WHERE record_id=@id`, pgx.StrictNamedArgs{
		"generation": generation,
		"version":    version,
		"status":     status,
		"diagnostic": diagnostic,
		"processed":  events.ProcessingProcessed,
		"id":         id,
	})
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

type projectionWrite struct {
	query, id string
	value     any
	ordered   bool
}

func saveProjection(ctx context.Context, tx pgx.Tx, executionID string, p events.Projection) error {
	sequence := int64(0)
	var startedAt *time.Time
	temporalExecutionID := ""
	if p.Order != nil {
		sequence = p.Order.Sequence
		startedAt = &p.Order.ExecutionStartedAt
	}
	if p.TemporalExecution != nil {
		temporalExecutionID = p.TemporalExecution.ID
	}
	if j := p.Execution; j != nil {
		state := events.ApplicationExecutionState(j.State)
		_, err := tx.Exec(ctx, `UPDATE executions SET repository=CASE WHEN accepted_snapshot IS NULL THEN @repository ELSE repository END,
   workflow=CASE WHEN accepted_snapshot IS NULL THEN @workflow ELSE workflow END,state=@state,accepted_snapshot=COALESCE(accepted_snapshot,@snapshot),
   projection_started_at=COALESCE(@started_at,projection_started_at),projection_temporal_execution_id=@temporal_execution_id,projection_sequence=@sequence
   WHERE id=@id AND (@started_at::timestamptz IS NULL OR projection_started_at IS NULL OR @started_at>projection_started_at OR
			(@started_at=projection_started_at AND (@temporal_execution_id>projection_temporal_execution_id OR (projection_temporal_execution_id=@temporal_execution_id AND @sequence>=projection_sequence))))`, pgx.StrictNamedArgs{
			"repository": j.Repository, "workflow": j.Workflow, "state": state, "snapshot": j.AcceptedSnapshot, "started_at": startedAt, "temporal_execution_id": temporalExecutionID, "sequence": sequence, "id": executionID,
		})
		if err != nil {
			return err
		}
	}
	var updates []projectionWrite
	if p.TemporalExecution != nil {
		updates = append(updates, projectionWrite{query: `INSERT INTO temporal_executions(id,execution_id,body,projection_sequence) VALUES(@id,@execution_id,@body,@sequence)
   ON CONFLICT(id) DO UPDATE SET body=temporal_executions.body || (EXCLUDED.body - 'collection_status' - 'collection_error' - 'pending_activities'),projection_sequence=EXCLUDED.projection_sequence
   WHERE EXCLUDED.projection_sequence>=temporal_executions.projection_sequence`, id: p.TemporalExecution.ID, value: p.TemporalExecution, ordered: true})
	}
	visits := p.Visits
	if p.Visit != nil {
		visits = append(append([]executionmodel.Visit(nil), visits...), *p.Visit)
	}
	for _, visit := range visits {
		key := visit.TemporalExecutionID + ":" + visit.StepID + ":" + strconv.Itoa(visit.Visit)
		updates = append(updates, projectionWrite{query: `INSERT INTO step_visits(id,execution_id,body,projection_sequence) VALUES(@id,@execution_id,@body,@sequence)
   ON CONFLICT(id) DO UPDATE SET body=step_visits.body || EXCLUDED.body,projection_sequence=EXCLUDED.projection_sequence WHERE EXCLUDED.projection_sequence>=step_visits.projection_sequence`, id: key, value: visit, ordered: true})
	}
	if p.Attempt != nil {
		if p.Order == nil && p.Attempt.WorkerObserved {
			// Worker capture establishes otherwise invisible retry identity. It
			// cannot overwrite scheduler lifecycle state or its ordered evidence.
			updates = append(updates, projectionWrite{query: `INSERT INTO activity_attempts(id,execution_id,body) VALUES(@id,@execution_id,@body)
   ON CONFLICT(id) DO UPDATE SET body=EXCLUDED.body || activity_attempts.body`, id: p.Attempt.ID, value: p.Attempt})
		} else {
			updates = append(updates, projectionWrite{query: `INSERT INTO activity_attempts(id,execution_id,body,projection_sequence) VALUES(@id,@execution_id,@body,@sequence)
   ON CONFLICT(id) DO UPDATE SET body=activity_attempts.body || EXCLUDED.body,projection_sequence=EXCLUDED.projection_sequence WHERE EXCLUDED.projection_sequence>=activity_attempts.projection_sequence`, id: p.Attempt.ID, value: p.Attempt, ordered: true})
		}
	}
	if p.Session != nil {
		updates = append(updates, projectionWrite{query: `INSERT INTO agent_sessions(id,execution_id,body) VALUES(@id,@execution_id,@body) ON CONFLICT(id) DO UPDATE SET body=EXCLUDED.body`, id: p.Session.ID, value: p.Session})
	}
	for _, update := range updates {
		body, err := encode(update.value)
		if err != nil {
			return err
		}
		args := pgx.StrictNamedArgs{"id": update.id, "execution_id": executionID, "body": body}
		if update.ordered {
			args["sequence"] = sequence
		}
		if _, err := tx.Exec(ctx, update.query, args); err != nil {
			return err
		}
	}
	return nil
}

// Reprocess queues one original, or all originals for an empty ID, for reinterpretation.
func (r *Repository) Reprocess(ctx context.Context, id string) error {
	_, err := r.pool.Exec(ctx, `UPDATE source_processing SET status=@status,diagnostic='' WHERE @id='' OR record_id=@id`, pgx.StrictNamedArgs{"status": events.ProcessingPending, "id": id})
	return err
}

// SessionEvents streams selected semantic records for summary reduction without
// reading raw terminal output into memory. The replaced source is excluded.
func (r *Repository) SessionEvents(ctx context.Context, sessionID, excludeID string, consume func(int64, events.Event) error) error {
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
		var event events.Event
		if err := json.Unmarshal(body, &event); err != nil {
			return err
		}
		if err := consume(sequence, event); err != nil {
			return err
		}
	}
	return rows.Err()
}
