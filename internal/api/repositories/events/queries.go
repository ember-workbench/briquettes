package events

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/ember-workbench/briquettes/internal/events"
)

// Events reads selected-generation events in publication order with the requested filters.
func (r *Repository) Events(ctx context.Context, filter events.Filter) (events.EventPage, error) {
	page := events.EventPage{Items: []events.Event{}, NextCursor: strconv.FormatInt(filter.After, 10)}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return page, err
	}
	defer func() {
		// Rollback is best-effort after commit or an earlier operation failure.
		_ = tx.Rollback(ctx)
	}()
	rows, err := tx.Query(ctx, `SELECT e.body,COALESCE(e.visit_id,'') FROM execution_events e
  JOIN source_processing p ON p.record_id=e.record_id AND p.selected_generation=e.generation
  WHERE e.execution_id=@execution_id AND e.cursor>@after AND (@session_id='' OR e.session_id=@session_id)
  AND (NOT @output_only OR e.source=ANY(@output_sources))
  AND (@attempt_id='' OR e.attempt_id=@attempt_id) AND (@source='' OR e.source=@source)
  AND (@event_type='' OR e.event_type=@event_type) AND (@include_raw OR NOT e.raw_output)
  ORDER BY e.cursor LIMIT @limit`, pgx.StrictNamedArgs{
		"execution_id":   filter.ExecutionID,
		"after":          filter.After,
		"session_id":     filter.SessionID,
		"attempt_id":     filter.AttemptID,
		"source":         filter.Source,
		"event_type":     filter.Type,
		"include_raw":    filter.IncludeRaw,
		"output_only":    filter.OutputOnly,
		"output_sources": []string{events.SourceWorker, events.SourceCodex, events.SourceClaude},
		"limit":          filter.Limit,
	})
	if err != nil {
		return page, err
	}
	for rows.Next() {
		var body []byte
		var visitID string
		if err := rows.Scan(&body, &visitID); err != nil {
			rows.Close()
			return page, err
		}
		var event events.Event
		if err := json.Unmarshal(body, &event); err != nil {
			rows.Close()
			return page, err
		}
		event.VisitID = visitID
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
		if err := tx.QueryRow(ctx, "SELECT COALESCE(MAX(cursor),@after) FROM execution_events WHERE execution_id=@execution_id", pgx.StrictNamedArgs{"after": filter.After, "execution_id": filter.ExecutionID}).Scan(&tip); err != nil {
			return page, err
		}
		if tip > filter.After {
			page.NextCursor = strconv.FormatInt(tip, 10)
		}
	}
	return page, tx.Commit(ctx)
}

// ExecutionExists reports whether the application execution is retained.
func (r *Repository) ExecutionExists(ctx context.Context, id string) error {
	var exists bool
	err := r.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM executions WHERE id=@id)", pgx.StrictNamedArgs{"id": id}).Scan(&exists)
	if err != nil {
		return err
	}
	if !exists {
		return events.ErrNotFound
	}
	return nil
}
