package executions

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/jackc/pgx/v5"

	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	"github.com/ember-workbench/briquettes/internal/events"
	temporalevents "github.com/ember-workbench/briquettes/internal/events/temporal"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

// Only selected normalized Temporal generations describe the execution journey.
// Publication cursors and projection_sequence describe processing, not occurrence.
const schedulerJourney = `WITH temporal_events AS (
  SELECT e.body,r.source_sequence,e.event_type FROM execution_events e
  JOIN source_processing p ON p.record_id=e.record_id AND p.selected_generation=e.generation
  JOIN source_records r ON r.id=e.record_id
  WHERE e.execution_id=@execution_id AND e.source=@temporal
) `

const orderedVisits = schedulerJourney + `, visit_events AS (
  SELECT body->>'temporal_execution_id' AS temporal_execution_id,body->>'step_id' AS step_id,
    (body->>'visit')::int AS visit,min(source_sequence) AS first_sequence
  FROM temporal_events WHERE body->>'step_id' IS NOT NULL
  GROUP BY body->>'temporal_execution_id',body->>'step_id',(body->>'visit')::int
), completed_visits AS (
  SELECT e.body->>'temporal_execution_id' AS temporal_execution_id,v.body->'invocation'->>'step_id' AS step_id,
    (v.body->'invocation'->>'visit')::int AS visit,min(v.position) AS position
  FROM temporal_events e
  CROSS JOIN LATERAL jsonb_array_elements(CASE
    WHEN jsonb_typeof(e.body->'payload'->'result'->'visits')='array'
    THEN e.body->'payload'->'result'->'visits' ELSE '[]'::jsonb END)
    WITH ORDINALITY AS v(body,position)
  WHERE e.event_type=@completed
  GROUP BY e.body->>'temporal_execution_id',v.body->'invocation'->>'step_id',(v.body->'invocation'->>'visit')::int
)
SELECT v.body FROM step_visits v
LEFT JOIN temporal_executions x ON x.id=v.body->>'temporal_execution_id' AND x.execution_id=v.execution_id
LEFT JOIN visit_events e ON e.temporal_execution_id=v.body->>'temporal_execution_id'
  AND e.step_id=v.body->>'step_id' AND e.visit=(v.body->>'visit')::int
LEFT JOIN completed_visits c ON c.temporal_execution_id=v.body->>'temporal_execution_id'
  AND c.step_id=v.body->>'step_id' AND c.visit=(v.body->>'visit')::int
WHERE v.execution_id=@execution_id
ORDER BY (x.body->>'started_at')::timestamptz NULLS LAST,v.body->>'temporal_execution_id',
  c.position NULLS LAST,e.first_sequence NULLS LAST,(v.body->>'visit')::int,v.body->>'step_id',v.id`

const orderedAttempts = schedulerJourney + `, activity_events AS (
  SELECT body->>'temporal_execution_id' AS temporal_execution_id,
    body->'payload'->'temporal_reference'->>'activity_id' AS activity_id,
    min(source_sequence) AS first_sequence
  FROM temporal_events WHERE body->'payload'->'temporal_reference'->>'activity_id' IS NOT NULL
  GROUP BY body->>'temporal_execution_id',body->'payload'->'temporal_reference'->>'activity_id'
)
SELECT a.body FROM activity_attempts a
LEFT JOIN temporal_executions x ON x.id=a.body->>'temporal_execution_id' AND x.execution_id=a.execution_id
LEFT JOIN activity_events e ON e.temporal_execution_id=a.body->>'temporal_execution_id' AND e.activity_id=a.body->>'activity_id'
WHERE a.execution_id=@execution_id
ORDER BY (x.body->>'started_at')::timestamptz NULLS LAST,a.body->>'temporal_execution_id',
  e.first_sequence NULLS LAST,(a.body->>'visit')::int,a.body->>'step_id',a.body->>'activity_id',
  (a.body->>'attempt')::int,a.id`

// Execution reads one retained application execution and its projected state.
func (r *Repository) Execution(ctx context.Context, id string) (executionmodel.Execution, error) {
	var job executionmodel.Execution
	var cursor int64
	err := r.pool.QueryRow(ctx, recordedExecutionSelect+` WHERE j.id=@id`, pgx.StrictNamedArgs{"id": id, "completed": temporalevents.ExecutionCompleted}).Scan(&job.ID, &job.Repository, &job.Workflow, &job.State, &cursor, &job.AcceptedSnapshot, &job.StartedAt, &job.ClosedAt, &job.PlanID, &job.SubmittedAt, &job.ExecutionResult)
	job.RecordedCursor = strconv.FormatInt(cursor, 10)
	return job, translate(err)
}

// Executions reads a cursor-paged set of retained application executions.
func (r *Repository) Executions(ctx context.Context, filter executionmodel.Filter) (executionmodel.Page, error) {
	page := executionmodel.Page{Items: []executionmodel.Execution{}, NextCursor: strconv.FormatInt(filter.After, 10)}
	rows, err := r.pool.Query(ctx, recordedExecutionSelect+`
  WHERE j.recorded_cursor>@after AND (@repository='' OR j.repository=@repository) AND (@status='' OR j.state=@status)
  ORDER BY j.recorded_cursor LIMIT @limit`, pgx.StrictNamedArgs{
		"completed":  temporalevents.ExecutionCompleted,
		"after":      filter.After,
		"repository": filter.Repository,
		"status":     filter.Status,
		"limit":      filter.Limit,
	})
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var job executionmodel.Execution
		var cursor int64
		if err := rows.Scan(&job.ID, &job.Repository, &job.Workflow, &job.State, &cursor, &job.AcceptedSnapshot, &job.StartedAt, &job.ClosedAt, &job.PlanID, &job.SubmittedAt, &job.ExecutionResult); err != nil {
			return page, err
		}
		job.RecordedCursor = strconv.FormatInt(cursor, 10)
		page.Items = append(page.Items, job)
		page.NextCursor = job.RecordedCursor
	}
	return page, rows.Err()
}

// Detail reads an execution and its ordered Temporal, visit, attempt and session observations.
func (r *Repository) Detail(ctx context.Context, id string) (executionapp.Detail, error) {
	result := executionapp.Detail{
		TemporalExecutions: []events.TemporalExecution{},
		Visits:             []executionmodel.Visit{},
		Attempts:           []executionmodel.Attempt{},
		Sessions:           []events.Session{},
	}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return result, err
	}
	defer tx.Rollback(ctx)
	var job executionmodel.Execution
	var cursor int64
	err = tx.QueryRow(ctx, recordedExecutionSelect+` WHERE j.id=@id`, pgx.StrictNamedArgs{"id": id, "completed": temporalevents.ExecutionCompleted}).Scan(&job.ID, &job.Repository, &job.Workflow, &job.State, &cursor, &job.AcceptedSnapshot, &job.StartedAt, &job.ClosedAt, &job.PlanID, &job.SubmittedAt, &job.ExecutionResult)
	if err != nil {
		return result, translate(err)
	}
	job.RecordedCursor = strconv.FormatInt(cursor, 10)
	result.Execution = job
	targets := []struct {
		query  string
		append func([]byte) error
		args   pgx.StrictNamedArgs
	}{
		{"SELECT body FROM temporal_executions WHERE execution_id=@execution_id ORDER BY (body->>'started_at')::timestamptz NULLS LAST,id", func(body []byte) error {
			var v events.TemporalExecution
			if err := json.Unmarshal(body, &v); err != nil {
				return err
			}
			result.TemporalExecutions = append(result.TemporalExecutions, v)
			return nil
		}, nil},
		{orderedVisits, func(body []byte) error {
			var v executionmodel.Visit
			if err := json.Unmarshal(body, &v); err != nil {
				return err
			}
			result.Visits = append(result.Visits, v)
			return nil
		}, pgx.StrictNamedArgs{"temporal": events.SourceTemporal, "completed": temporalevents.ExecutionCompleted}},
		{orderedAttempts, func(body []byte) error {
			var v executionmodel.Attempt
			if err := json.Unmarshal(body, &v); err != nil {
				return err
			}
			result.Attempts = append(result.Attempts, v)
			return nil
		}, pgx.StrictNamedArgs{"temporal": events.SourceTemporal}},
		{"SELECT body FROM agent_sessions WHERE execution_id=@execution_id ORDER BY id", func(body []byte) error {
			var v events.Session
			if err := json.Unmarshal(body, &v); err != nil {
				return err
			}
			result.Sessions = append(result.Sessions, v)
			return nil
		}, nil},
	}
	for _, target := range targets {
		if target.args == nil {
			target.args = pgx.StrictNamedArgs{}
		}
		target.args["execution_id"] = id
		rows, err := tx.Query(ctx, target.query, target.args)
		if err != nil {
			return result, err
		}
		for rows.Next() {
			var body []byte
			if err := rows.Scan(&body); err != nil {
				rows.Close()
				return result, err
			}
			if err := target.append(body); err != nil {
				rows.Close()
				return result, err
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return result, err
		}
	}
	err = tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE p.status=@pending),count(*) FILTER (WHERE p.status=@failed),
  count(*) FILTER (WHERE p.status=@unsupported),count(*) FILTER (WHERE p.status=@processed)
  FROM source_processing p JOIN source_records r ON r.id=p.record_id WHERE r.execution_id=@execution_id`, pgx.StrictNamedArgs{
		"pending":      events.ProcessingPending,
		"failed":       events.ProcessingFailed,
		"unsupported":  events.ProcessingUnsupported,
		"processed":    events.ProcessingProcessed,
		"execution_id": id,
	}).Scan(&result.Processing.Pending, &result.Processing.Failed, &result.Processing.Unsupported, &result.Processing.Processed)
	if err != nil {
		return result, err
	}
	return result, tx.Commit(ctx)
}

// Execution timestamps are query projections, never written back to the executions table.
const recordedExecutionSelect = `SELECT j.id,j.repository,j.workflow,j.state,j.recorded_cursor,j.accepted_snapshot,
 (SELECT MIN((body->>'started_at')::timestamptz) FROM temporal_executions WHERE execution_id=j.id),
 (SELECT (body->>'closed_at')::timestamptz FROM temporal_executions WHERE execution_id=j.id
  ORDER BY (body->>'started_at')::timestamptz DESC NULLS LAST,id DESC LIMIT 1),j.plan_id,j.submitted_at,
 (SELECT e.body->'payload'->'result' FROM execution_events e
  JOIN source_processing p ON p.record_id=e.record_id AND p.selected_generation=e.generation
  WHERE e.execution_id=j.id AND e.event_type=@completed
    AND e.body->>'temporal_execution_id'=j.projection_temporal_execution_id
  ORDER BY e.cursor DESC LIMIT 1)
 FROM executions j`
