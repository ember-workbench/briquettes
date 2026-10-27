package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/ember-workbench/briquettes/internal/history"
)

func (r *Repository) Repositories(ctx context.Context, filter history.RepositoryFilter) (history.RepositoryPage, error) {
	page := history.RepositoryPage{Items: []string{}}
	rows, err := r.pool.Query(ctx, `SELECT DISTINCT repository COLLATE "C" FROM runs
 WHERE repository<>'' AND repository COLLATE "C">@after ORDER BY repository COLLATE "C" LIMIT @limit`, pgx.StrictNamedArgs{"after": filter.After, "limit": filter.Limit + 1})
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var repository string
		if err := rows.Scan(&repository); err != nil {
			return page, err
		}
		page.Items = append(page.Items, repository)
	}
	if err := rows.Err(); err != nil {
		return page, err
	}
	if len(page.Items) > filter.Limit {
		page.Items = page.Items[:filter.Limit]
		page.NextCursor = page.Items[len(page.Items)-1]
	}
	return page, nil
}

// Execution timestamps are query projections, never written back to the runs table.
const recordedRunSelect = `SELECT j.id,j.repository,j.workflow,j.state,j.recorded_cursor,j.accepted_snapshot,
 (SELECT MIN((body->>'started_at')::timestamptz) FROM executions WHERE run_id=j.id),
 (SELECT (body->>'closed_at')::timestamptz FROM executions WHERE run_id=j.id
  ORDER BY (body->>'started_at')::timestamptz DESC NULLS LAST,id DESC LIMIT 1),j.plan_id,j.submitted_at,
 (SELECT e.body->'payload'->'result' FROM execution_events e
  JOIN source_processing p ON p.record_id=e.record_id AND p.selected_generation=e.generation
  WHERE e.run_id=j.id AND e.event_type=@completed
    AND e.body->>'execution_id'=j.projection_execution_id
  ORDER BY e.cursor DESC LIMIT 1)
 FROM runs j`
