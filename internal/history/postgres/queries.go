package postgres

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/schedulerhistory"
)

// Only selected normalized scheduler generations describe the execution journey.
// Publication cursors and projection_sequence describe processing, not occurrence.
const schedulerJourney = `WITH scheduler_events AS (
  SELECT e.body,r.source_sequence,e.event_type FROM execution_events e
  JOIN source_processing p ON p.record_id=e.record_id AND p.selected_generation=e.generation
  JOIN source_records r ON r.id=e.record_id
  WHERE e.job_id=@job_id AND e.source=@scheduler
) `

const orderedVisits = schedulerJourney + `, visit_events AS (
  SELECT body->>'execution_id' AS execution_id,body->>'step_id' AS step_id,
    (body->>'visit')::int AS visit,min(source_sequence) AS first_sequence
  FROM scheduler_events WHERE body->>'step_id' IS NOT NULL
  GROUP BY body->>'execution_id',body->>'step_id',(body->>'visit')::int
), completed_visits AS (
  SELECT e.body->>'execution_id' AS execution_id,v.body->'invocation'->>'step_id' AS step_id,
    (v.body->'invocation'->>'visit')::int AS visit,min(v.position) AS position
  FROM scheduler_events e
  CROSS JOIN LATERAL jsonb_array_elements(CASE
    WHEN jsonb_typeof(e.body->'payload'->'result'->'history')='array'
    THEN e.body->'payload'->'result'->'history' ELSE '[]'::jsonb END)
    WITH ORDINALITY AS v(body,position)
  WHERE e.event_type=@completed
  GROUP BY e.body->>'execution_id',v.body->'invocation'->>'step_id',(v.body->'invocation'->>'visit')::int
)
SELECT v.body FROM step_visits v
LEFT JOIN executions x ON x.id=v.body->>'execution_id' AND x.job_id=v.job_id
LEFT JOIN visit_events e ON e.execution_id=v.body->>'execution_id'
  AND e.step_id=v.body->>'step_id' AND e.visit=(v.body->>'visit')::int
LEFT JOIN completed_visits c ON c.execution_id=v.body->>'execution_id'
  AND c.step_id=v.body->>'step_id' AND c.visit=(v.body->>'visit')::int
WHERE v.job_id=@job_id
ORDER BY (x.body->>'started_at')::timestamptz NULLS LAST,v.body->>'execution_id',
  c.position NULLS LAST,e.first_sequence NULLS LAST,(v.body->>'visit')::int,v.body->>'step_id',v.id`

const orderedAttempts = schedulerJourney + `, activity_events AS (
  SELECT body->>'execution_id' AS execution_id,
    body->'payload'->'provider_reference'->>'activity_id' AS activity_id,
    min(source_sequence) AS first_sequence
  FROM scheduler_events WHERE body->'payload'->'provider_reference'->>'activity_id' IS NOT NULL
  GROUP BY body->>'execution_id',body->'payload'->'provider_reference'->>'activity_id'
)
SELECT a.body FROM activity_attempts a
LEFT JOIN executions x ON x.id=a.body->>'execution_id' AND x.job_id=a.job_id
LEFT JOIN activity_events e ON e.execution_id=a.body->>'execution_id' AND e.activity_id=a.body->>'activity_id'
WHERE a.job_id=@job_id
ORDER BY (x.body->>'started_at')::timestamptz NULLS LAST,a.body->>'execution_id',
  e.first_sequence NULLS LAST,(a.body->>'visit')::int,a.body->>'step_id',a.body->>'activity_id',
  (a.body->>'attempt')::int,a.id`

func (r *Repository) Events(ctx context.Context, filter history.Filter) (history.EventPage, error) {
	page := history.EventPage{Items: []history.Event{}, NextCursor: strconv.FormatInt(filter.After, 10)}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return page, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT e.body FROM execution_events e
  JOIN source_processing p ON p.record_id=e.record_id AND p.selected_generation=e.generation
  WHERE e.job_id=@job_id AND e.cursor>@after AND (@session_id='' OR e.session_id=@session_id)
  AND (@attempt_id='' OR e.attempt_id=@attempt_id) AND (@source='' OR e.source=@source)
  AND (@event_type='' OR e.event_type=@event_type) AND (@include_raw OR NOT e.raw_output)
  ORDER BY e.cursor LIMIT @limit`, pgx.StrictNamedArgs{
		"job_id":      filter.JobID,
		"after":       filter.After,
		"session_id":  filter.SessionID,
		"attempt_id":  filter.AttemptID,
		"source":      filter.Source,
		"event_type":  filter.Type,
		"include_raw": filter.IncludeRaw,
		"limit":       filter.Limit,
	})
	if err != nil {
		return page, err
	}
	for rows.Next() {
		var body []byte
		if err := rows.Scan(&body); err != nil {
			rows.Close()
			return page, err
		}
		var event history.Event
		if err := json.Unmarshal(body, &event); err != nil {
			rows.Close()
			return page, err
		}
		page.Items = append(page.Items, event)
		page.NextCursor = event.Cursor
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return page, err
	}
	if len(page.Items) < filter.Limit {
		// Same repeatable-read snapshot: advancing over filtered records cannot skip
		// an event committed between the page query and the high-water query.
		var tip int64
		if err := tx.QueryRow(ctx, "SELECT COALESCE(MAX(cursor),@after) FROM execution_events WHERE job_id=@job_id", pgx.StrictNamedArgs{"after": filter.After, "job_id": filter.JobID}).Scan(&tip); err != nil {
			return page, err
		}
		if tip > filter.After {
			page.NextCursor = strconv.FormatInt(tip, 10)
		}
	}
	return page, tx.Commit(ctx)
}

func (r *Repository) Job(ctx context.Context, id string) (history.Job, error) {
	var job history.Job
	var cursor int64
	err := r.pool.QueryRow(ctx, recordedJobSelect+` WHERE j.id=@id`, pgx.StrictNamedArgs{"id": id}).Scan(&job.ID, &job.Repository, &job.Workflow, &job.State, &cursor, &job.AcceptedSnapshot, &job.StartedAt, &job.ClosedAt)
	job.RecordedCursor = strconv.FormatInt(cursor, 10)
	return job, translate(err)
}

func (r *Repository) Jobs(ctx context.Context, filter history.JobFilter) (history.JobPage, error) {
	page := history.JobPage{Items: []history.Job{}, NextCursor: strconv.FormatInt(filter.After, 10)}
	rows, err := r.pool.Query(ctx, recordedJobSelect+`
  WHERE j.recorded_cursor>@after AND (@repository='' OR j.repository=@repository) AND (@status='' OR j.state=@status)
  ORDER BY j.recorded_cursor LIMIT @limit`, pgx.StrictNamedArgs{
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
		var job history.Job
		var cursor int64
		if err := rows.Scan(&job.ID, &job.Repository, &job.Workflow, &job.State, &cursor, &job.AcceptedSnapshot, &job.StartedAt, &job.ClosedAt); err != nil {
			return page, err
		}
		job.RecordedCursor = strconv.FormatInt(cursor, 10)
		page.Items = append(page.Items, job)
		page.NextCursor = job.RecordedCursor
	}
	return page, rows.Err()
}

func (r *Repository) History(ctx context.Context, id string) (history.JobHistory, error) {
	result := history.JobHistory{
		Executions: []history.Execution{},
		Visits:     []history.Visit{},
		Attempts:   []history.Attempt{},
		Sessions:   []history.Session{},
	}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return result, err
	}
	defer tx.Rollback(ctx)
	var job history.Job
	var cursor int64
	err = tx.QueryRow(ctx, recordedJobSelect+` WHERE j.id=@id`, pgx.StrictNamedArgs{"id": id}).Scan(&job.ID, &job.Repository, &job.Workflow, &job.State, &cursor, &job.AcceptedSnapshot, &job.StartedAt, &job.ClosedAt)
	if err != nil {
		return result, translate(err)
	}
	job.RecordedCursor = strconv.FormatInt(cursor, 10)
	result.Job = job
	targets := []struct {
		query  string
		append func([]byte) error
		args   pgx.StrictNamedArgs
	}{
		{"SELECT body FROM executions WHERE job_id=@job_id ORDER BY (body->>'started_at')::timestamptz NULLS LAST,id", func(body []byte) error {
			var v history.Execution
			if err := json.Unmarshal(body, &v); err != nil {
				return err
			}
			result.Executions = append(result.Executions, v)
			return nil
		}, nil},
		{orderedVisits, func(body []byte) error {
			var v history.Visit
			if err := json.Unmarshal(body, &v); err != nil {
				return err
			}
			result.Visits = append(result.Visits, v)
			return nil
		}, pgx.StrictNamedArgs{"scheduler": history.SourceScheduler, "completed": schedulerhistory.ExecutionCompleted}},
		{orderedAttempts, func(body []byte) error {
			var v history.Attempt
			if err := json.Unmarshal(body, &v); err != nil {
				return err
			}
			result.Attempts = append(result.Attempts, v)
			return nil
		}, pgx.StrictNamedArgs{"scheduler": history.SourceScheduler}},
		{"SELECT body FROM agent_sessions WHERE job_id=@job_id ORDER BY id", func(body []byte) error {
			var v history.Session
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
		target.args["job_id"] = id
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
  FROM source_processing p JOIN source_records r ON r.id=p.record_id WHERE r.job_id=@job_id`, pgx.StrictNamedArgs{
		"pending":     history.ProcessingPending,
		"failed":      history.ProcessingFailed,
		"unsupported": history.ProcessingUnsupported,
		"processed":   history.ProcessingProcessed,
		"job_id":      id,
	}).Scan(&result.Processing.Pending, &result.Processing.Failed, &result.Processing.Unsupported, &result.Processing.Processed)
	if err != nil {
		return result, err
	}
	return result, tx.Commit(ctx)
}
