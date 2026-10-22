package postgres

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/ember-workbench/briquettes/internal/history"
)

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
	err := r.pool.QueryRow(ctx, `SELECT id,repository,workflow,state,recorded_cursor,accepted_snapshot FROM jobs WHERE id=@id`, pgx.StrictNamedArgs{"id": id}).Scan(&job.ID, &job.Repository, &job.Workflow, &job.State, &cursor, &job.AcceptedSnapshot)
	job.RecordedCursor = strconv.FormatInt(cursor, 10)
	return job, translate(err)
}

func (r *Repository) Jobs(ctx context.Context, filter history.JobFilter) (history.JobPage, error) {
	page := history.JobPage{Items: []history.Job{}, NextCursor: strconv.FormatInt(filter.After, 10)}
	rows, err := r.pool.Query(ctx, `SELECT id,repository,workflow,state,recorded_cursor,accepted_snapshot FROM jobs
  WHERE recorded_cursor>@after AND (@repository='' OR repository=@repository) AND (@status='' OR state=@status)
  ORDER BY recorded_cursor LIMIT @limit`, pgx.StrictNamedArgs{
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
		if err := rows.Scan(&job.ID, &job.Repository, &job.Workflow, &job.State, &cursor, &job.AcceptedSnapshot); err != nil {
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
	err = tx.QueryRow(ctx, `SELECT id,repository,workflow,state,recorded_cursor,accepted_snapshot FROM jobs WHERE id=@id`, pgx.StrictNamedArgs{"id": id}).Scan(&job.ID, &job.Repository, &job.Workflow, &job.State, &cursor, &job.AcceptedSnapshot)
	if err != nil {
		return result, translate(err)
	}
	job.RecordedCursor = strconv.FormatInt(cursor, 10)
	result.Job = job
	targets := []struct {
		query  string
		append func([]byte) error
	}{
		{"SELECT body FROM executions WHERE job_id=@job_id ORDER BY id", func(body []byte) error {
			var v history.Execution
			if err := json.Unmarshal(body, &v); err != nil {
				return err
			}
			result.Executions = append(result.Executions, v)
			return nil
		}},
		{"SELECT body FROM step_visits WHERE job_id=@job_id ORDER BY id", func(body []byte) error {
			var v history.Visit
			if err := json.Unmarshal(body, &v); err != nil {
				return err
			}
			result.Visits = append(result.Visits, v)
			return nil
		}},
		{"SELECT body FROM activity_attempts WHERE job_id=@job_id ORDER BY id", func(body []byte) error {
			var v history.Attempt
			if err := json.Unmarshal(body, &v); err != nil {
				return err
			}
			result.Attempts = append(result.Attempts, v)
			return nil
		}},
		{"SELECT body FROM agent_sessions WHERE job_id=@job_id ORDER BY id", func(body []byte) error {
			var v history.Session
			if err := json.Unmarshal(body, &v); err != nil {
				return err
			}
			result.Sessions = append(result.Sessions, v)
			return nil
		}},
	}
	for _, target := range targets {
		rows, err := tx.Query(ctx, target.query, pgx.StrictNamedArgs{"job_id": id})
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
