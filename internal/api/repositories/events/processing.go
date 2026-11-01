package events

import (
	"context"
	"encoding/json"
	"fmt"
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
	defer func() {
		// Rollback is best-effort after commit or an earlier operation failure.
		_ = tx.Rollback(ctx)
	}()
	var generation int
	var envelope, raw []byte
	var receivedAt time.Time
	var sourceVisitID string
	err = tx.QueryRow(ctx, `SELECT p.generation,r.envelope,r.body,r.received_at,COALESCE(r.visit_id,'')
  FROM source_processing p JOIN source_records r ON r.id=p.record_id WHERE p.record_id=@id FOR UPDATE OF p`, pgx.StrictNamedArgs{"id": id}).Scan(&generation, &envelope, &raw, &receivedAt, &sourceVisitID)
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
		// Acquire entity-association locks before publication/visit writes so
		// concurrent records use one lock order, including first observations.
		if result.Projection.Attempt != nil {
			correlation, err := bindStoredVisit(ctx, tx, record.ExecutionID, result.Projection.Attempt.ID,
				attemptVisitAssociation,
				events.Correlation{TemporalExecutionID: result.Projection.Attempt.TemporalExecutionID, StepID: result.Projection.Attempt.StepID, Visit: result.Projection.Attempt.Visit, WorkerID: result.Projection.Attempt.WorkerID})
			if err != nil {
				return err
			}
			result.Projection.Attempt.TemporalExecutionID, result.Projection.Attempt.StepID, result.Projection.Attempt.Visit, result.Projection.Attempt.WorkerID = correlation.TemporalExecutionID, correlation.StepID, correlation.Visit, correlation.WorkerID
		}
		if result.Projection.Session != nil {
			correlation, err := bindStoredVisit(ctx, tx, record.ExecutionID, result.Projection.Session.ID,
				sessionVisitAssociation, result.Projection.Session.Correlation)
			if err != nil {
				return err
			}
			result.Projection.Session.Correlation = correlation
		}
		selectedVisitID := sourceVisitID
		ambiguousVisit := false
		for ordinal, event := range result.Events {
			cursor, err := publication.NextCursor(ctx, tx)
			if err != nil {
				return err
			}
			event = events.BindPublication(record, event, generation, version, ordinal, cursor, receivedAt)
			// A captured application correlation is fixed. Provider-only records can
			// acquire a corrected association when their selected interpretation changes.
			if record.StepID != "" && record.Visit > 0 {
				if event.StepID != record.StepID || event.Visit != record.Visit {
					return fmt.Errorf("%w: captured visit association changed", events.ErrConflict)
				}
				event.VisitID = sourceVisitID
			}
			if event.VisitID == "" {
				event.VisitID, err = ensureCapturedVisit(ctx, tx, record.ExecutionID, event.Correlation)
				if err != nil {
					return err
				}
			}
			if ordinal == 0 {
				selectedVisitID = event.VisitID
			} else if selectedVisitID != event.VisitID {
				selectedVisitID = ""
				ambiguousVisit = true
			}

			body, err := encode(event)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO execution_events(cursor,record_id,generation,ordinal,execution_id,session_id,attempt_id,source,event_type,raw_output,body,visit_id)
    VALUES(@cursor,@record_id,@generation,@ordinal,@execution_id,@session_id,@attempt_id,@source,@event_type,@raw_output,@body,@visit_id)`, pgx.StrictNamedArgs{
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
				"visit_id":     visitReference(event.VisitID),
				"body":         body,
			})
			if err != nil {
				return fmt.Errorf("publish normalized event: %w", err)
			}
		}
		if ambiguousVisit {
			selectedVisitID = ""
		}
		if _, err := tx.Exec(ctx, "UPDATE source_records SET visit_id=@visit_id WHERE id=@id", pgx.StrictNamedArgs{"visit_id": visitReference(selectedVisitID), "id": record.ID}); err != nil {
			return err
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
		id, err := ensureVisit(ctx, tx, executionID, visit)
		if err != nil {
			return err
		}
		if id == "" {
			return fmt.Errorf("%w: visit identity", events.ErrInvalid)
		}
		visit.ID = id
		updates = append(updates, projectionWrite{query: `UPDATE step_visits SET body=body || @body::jsonb,projection_sequence=@sequence
 WHERE id=@id AND execution_id=@execution_id AND @sequence>=projection_sequence`, id: visit.ID, value: visit, ordered: true})
	}
	if p.Attempt != nil {
		id, err := ensureVisit(ctx, tx, executionID, executionmodel.Visit{TemporalExecutionID: p.Attempt.TemporalExecutionID, StepID: p.Attempt.StepID, Visit: p.Attempt.Visit, WorkerID: p.Attempt.WorkerID})
		if err != nil {
			return err
		}
		p.Attempt.VisitID = id
		if p.Order == nil && p.Attempt.WorkerObserved {
			// Worker capture establishes otherwise invisible retry identity. It
			// cannot overwrite scheduler lifecycle state or its ordered evidence.
			updates = append(updates, projectionWrite{query: `INSERT INTO activity_attempts(id,execution_id,body,visit_id) VALUES(@id,@execution_id,@body,@visit_id)
   ON CONFLICT(id) DO UPDATE SET body=EXCLUDED.body || activity_attempts.body,visit_id=COALESCE(activity_attempts.visit_id,EXCLUDED.visit_id) WHERE activity_attempts.visit_id IS NULL OR EXCLUDED.visit_id IS NULL OR activity_attempts.visit_id=EXCLUDED.visit_id`, id: p.Attempt.ID, value: p.Attempt})
		} else {
			updates = append(updates, projectionWrite{query: `INSERT INTO activity_attempts(id,execution_id,body,projection_sequence,visit_id) VALUES(@id,@execution_id,@body,@sequence,@visit_id)
   ON CONFLICT(id) DO UPDATE SET visit_id=COALESCE(activity_attempts.visit_id,EXCLUDED.visit_id),body=activity_attempts.body || EXCLUDED.body,projection_sequence=EXCLUDED.projection_sequence WHERE EXCLUDED.projection_sequence>=activity_attempts.projection_sequence AND (activity_attempts.visit_id IS NULL OR EXCLUDED.visit_id IS NULL OR activity_attempts.visit_id=EXCLUDED.visit_id)`, id: p.Attempt.ID, value: p.Attempt, ordered: true})
		}
	}
	if p.Session != nil {
		id, err := ensureCapturedVisit(ctx, tx, executionID, p.Session.Correlation)
		if err != nil {
			return err
		}
		p.Session.VisitID = id
		updates = append(updates, projectionWrite{query: `INSERT INTO agent_sessions(id,execution_id,body,visit_id) VALUES(@id,@execution_id,@body,@visit_id) ON CONFLICT(id) DO UPDATE SET body=EXCLUDED.body,visit_id=COALESCE(agent_sessions.visit_id,EXCLUDED.visit_id) WHERE agent_sessions.visit_id IS NULL OR EXCLUDED.visit_id IS NULL OR agent_sessions.visit_id=EXCLUDED.visit_id`, id: p.Session.ID, value: p.Session})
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
		switch v := update.value.(type) {
		case *executionmodel.Attempt:
			args["visit_id"] = visitReference(v.VisitID)
		case *events.Session:
			args["visit_id"] = visitReference(v.VisitID)
		}
		command, err := tx.Exec(ctx, update.query, args)
		if err != nil {
			return err
		}
		if command.RowsAffected() == 0 {
			var associationQuery, expectedID string
			switch v := update.value.(type) {
			case *executionmodel.Attempt:
				associationQuery = "SELECT COALESCE(visit_id,'') FROM activity_attempts WHERE id=@id"
				expectedID = v.VisitID
			case *events.Session:
				associationQuery = "SELECT COALESCE(visit_id,'') FROM agent_sessions WHERE id=@id"
				expectedID = v.VisitID
			}
			if associationQuery != "" && expectedID != "" {
				var storedID string
				if err := tx.QueryRow(ctx, associationQuery, pgx.StrictNamedArgs{"id": update.id}).Scan(&storedID); err != nil {
					return err
				}
				if storedID != "" && storedID != expectedID {
					return fmt.Errorf("%w: persisted visit association changed", events.ErrConflict)
				}
			}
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
