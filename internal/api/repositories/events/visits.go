package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/ember-workbench/briquettes/internal/events"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

// ensureVisit establishes the canonical application identity at write time.
// Existing keys win, including when a record was imported or originally created
// using another derivation. Provider correlation is only a lookup into this map.
func ensureVisit(ctx context.Context, tx pgx.Tx, executionID string, visit executionmodel.Visit) (string, error) {
	if visit.StepID == "" || visit.Visit < 1 {
		return "", nil
	}
	args := pgx.StrictNamedArgs{"execution_id": executionID, "scope": visit.TemporalExecutionID, "step": visit.StepID, "number": visit.Visit}
	var id, worker, revision, operation string
	err := tx.QueryRow(ctx, `SELECT id,COALESCE(body->>'worker_id',''),COALESCE(body->>'worker_revision',''),COALESCE(body->>'operation','') FROM step_visits WHERE execution_id=@execution_id AND temporal_execution_id=@scope AND step_id=@step AND visit_number=@number`, args).Scan(&id, &worker, &revision, &operation)
	if err == nil {
		if (worker == "" && visit.WorkerID != "") || (revision == "" && visit.WorkerRevision != "") || (operation == "" && visit.Operation != "") {
			if err := enrichVisit(ctx, tx, id, visit); err != nil {
				return "", err
			}
		}
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("read persisted visit identity: %w", err)
	}
	visit.ID = executionmodel.VisitID(executionID, visit.TemporalExecutionID, visit.StepID, visit.Visit)
	if visit.State == "" {
		visit.State = events.StateUnknown
	}
	body, err := encode(visit)
	if err != nil {
		return "", err
	}
	args["id"], args["body"] = visit.ID, body
	err = tx.QueryRow(ctx, `INSERT INTO step_visits(id,execution_id,temporal_execution_id,step_id,visit_number,body)
 VALUES(@id,@execution_id,@scope,@step,@number,@body)
 ON CONFLICT(execution_id,temporal_execution_id,step_id,visit_number)
 DO UPDATE SET body=step_visits.body || jsonb_strip_nulls(jsonb_build_object(
 'worker_id',CASE WHEN COALESCE(step_visits.body->>'worker_id','')='' THEN NULLIF(EXCLUDED.body->>'worker_id','') END,
 'worker_revision',CASE WHEN COALESCE(step_visits.body->>'worker_revision','')='' THEN NULLIF(EXCLUDED.body->>'worker_revision','') END,
 'operation',CASE WHEN COALESCE(step_visits.body->>'operation','')='' THEN NULLIF(EXCLUDED.body->>'operation','') END
 )) RETURNING id`, args).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("persist visit identity: %w", err)
	}
	return id, nil
}

func ensureCapturedVisit(ctx context.Context, tx pgx.Tx, executionID string, correlation events.Correlation) (string, error) {
	return ensureVisit(ctx, tx, executionID, executionmodel.Visit{TemporalExecutionID: correlation.TemporalExecutionID, StepID: correlation.StepID, Visit: correlation.Visit, WorkerID: correlation.WorkerID, WorkerRevision: correlation.WorkerRevision})
}

func visitReference(id string) any {
	if id == "" {
		return nil
	}
	return id
}

// Later capture can fill metadata that was unknown when the visit was first
// observed. It cannot replace established metadata, lifecycle state or identity.
func enrichVisit(ctx context.Context, tx pgx.Tx, id string, visit executionmodel.Visit) error {
	_, err := tx.Exec(ctx, `UPDATE step_visits SET body=body || jsonb_strip_nulls(jsonb_build_object(
 'worker_id',CASE WHEN COALESCE(body->>'worker_id','')='' THEN NULLIF(@worker,'') END,
 'worker_revision',CASE WHEN COALESCE(body->>'worker_revision','')='' THEN NULLIF(@revision,'') END,
 'operation',CASE WHEN COALESCE(body->>'operation','')='' THEN NULLIF(@operation,'') END
 )) WHERE id=@id`, pgx.StrictNamedArgs{"id": id, "worker": visit.WorkerID, "revision": visit.WorkerRevision, "operation": visit.Operation})
	if err != nil {
		return fmt.Errorf("enrich persisted visit: %w", err)
	}
	return nil
}

type visitAssociationKind string

const (
	attemptVisitAssociation  visitAssociationKind = "attempt"
	sessionVisitAssociation  visitAssociationKind = "session"
	visitAssociationLockSeed int64                = 0
)

// bindStoredVisit checks supplied correlation against an entity's established
// association and fills omitted fields from that persisted visit. The database
// transaction lock also serializes first writes, when no entity row exists yet.
func bindStoredVisit(ctx context.Context, tx pgx.Tx, executionID, id string, kind visitAssociationKind, input events.Correlation) (events.Correlation, error) {
	var query string
	switch kind {
	case attemptVisitAssociation:
		query = "SELECT COALESCE(visit_id,'') FROM activity_attempts WHERE id=@id AND execution_id=@execution_id FOR UPDATE"
	case sessionVisitAssociation:
		query = "SELECT COALESCE(visit_id,'') FROM agent_sessions WHERE id=@id AND execution_id=@execution_id FOR UPDATE"
	default:
		return input, fmt.Errorf("%w: visit association kind", events.ErrInvalid)
	}
	key, err := json.Marshal([]string{executionID, string(kind), id})
	if err != nil {
		return input, err
	}
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended(@entity_key,@seed))", pgx.StrictNamedArgs{"entity_key": string(key), "seed": visitAssociationLockSeed}); err != nil {
		return input, err
	}
	var visitID string
	err = tx.QueryRow(ctx, query, pgx.StrictNamedArgs{"id": id, "execution_id": executionID}).Scan(&visitID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && visitID == "") {
		return input, nil
	}
	if err != nil {
		return input, err
	}
	var scope, step, worker, revision string
	var number int
	err = tx.QueryRow(ctx, `SELECT temporal_execution_id,step_id,visit_number,COALESCE(body->>'worker_id',''),COALESCE(body->>'worker_revision','') FROM step_visits WHERE id=@id AND execution_id=@execution_id`, pgx.StrictNamedArgs{"id": visitID, "execution_id": executionID}).Scan(&scope, &step, &number, &worker, &revision)
	if err != nil {
		return input, err
	}
	if (input.TemporalExecutionID != "" && input.TemporalExecutionID != scope) || (input.StepID != "" && input.StepID != step) || (input.Visit > 0 && input.Visit != number) {
		return input, fmt.Errorf("%w: persisted visit association changed", events.ErrConflict)
	}
	input.ExecutionID = executionID
	input.TemporalExecutionID, input.StepID, input.Visit = scope, step, number
	if input.WorkerID == "" {
		input.WorkerID = worker
	}
	if input.WorkerRevision == "" {
		input.WorkerRevision = revision
	}
	return input, nil
}
