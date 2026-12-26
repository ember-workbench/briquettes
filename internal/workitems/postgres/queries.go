package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/pgxtx"
)

// Queries builds read models using the caller's transaction when present.
type Queries struct{ pool *pgxpool.Pool }

// NewQueries uses the caller-owned pool for work item projections.
func NewQueries(pool *pgxpool.Pool) *Queries { return &Queries{pool: pool} }

// Project only public work-item fields. Unused delegates stay in the roster.
// Ordering in the aggregate preserves each expert's delegation submission order.
const itemQuery = `
	SELECT w.id, w.title, w.description, w.repository_id, w.repository_name, w.repository_url, w.base_branch,
	       w.status, w.status_reason, w.summary, w.team_key, f.expert_id, coalesce(f.session_id, ''),
	       (SELECT jsonb_object_agg(e.expert_id, jsonb_build_object(
	          'session_id', coalesce(e.session_id, ''), 'delegations', e.delegations))
	        FROM (
	         SELECT t.expert_id, m.session_id,
	                jsonb_agg(jsonb_build_object('delegation_id', t.id) ORDER BY t.position) AS delegations
	         FROM delegations t
	         JOIN work_item_experts m USING (work_item_id, expert_id)
	         WHERE t.work_item_id = w.id
	         GROUP BY t.expert_id, m.session_id
	        ) e),
	       s.status, s.expires_at, coalesce(s.error_message, ''), s.template_id::text, s.template_name
	FROM work_items w
	JOIN work_item_experts f ON f.work_item_id = w.id AND f.is_foreman
	JOIN work_item_sandboxes s ON s.work_item_id = w.id
`

func scanItem(row pgx.Row) (workitems.Detail, error) {
	var w workitems.Detail
	var status *string
	var expiry *time.Time
	var failure string
	err := row.Scan(&w.ID, &w.Title, &w.Description, &w.Repository.ID, &w.Repository.Name, &w.Repository.URL, &w.Repository.BaseBranch,
		&w.Status, &w.StatusReason, &w.Summary, &w.Team, &w.Foreman.ExpertID, &w.Foreman.SessionID,
		&w.Experts, &status, &expiry, &failure, &w.SandboxTemplate.ID, &w.SandboxTemplate.Name)
	if err != nil {
		return workitems.Detail{}, postgres.Classify(err)
	}
	if w.Experts == nil {
		w.Experts = make(map[string]workitems.ExpertSession)
	}
	w.CancellationRequested = w.Status == string(workitems.StatusCanceled)
	if status != nil {
		w.Sandbox = &workitems.SandboxView{Status: *status, ExpiresAt: expiry, Error: failure}
	}
	return w, nil
}

// GetWorkItem reads the work item, including before its Foreman conversation is bound.
func (db *Queries) GetWorkItem(ctx context.Context, id workitems.ID) (workitems.Detail, error) {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return workitems.Detail{}, postgres.Classify(err)
	}
	if !id.Valid() {
		return workitems.Detail{}, apperr.ErrInvalid
	}
	if err := db.authorizeMember(ctx, id); err != nil {
		return workitems.Detail{}, postgres.Classify(err)
	}
	return scanItem(conn.QueryRow(ctx, itemQuery+"WHERE w.id = @id", pgx.StrictNamedArgs{"id": id}))
}

// FindWorkItems returns assigned work items, newest first.
func (db *Queries) FindWorkItems(ctx context.Context) ([]workitems.Detail, error) {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return nil, postgres.Classify(err)
	}
	rows, err := conn.Query(ctx, itemQuery+"ORDER BY w.created_at DESC, w.id")
	if err != nil {
		return nil, postgres.Classify(err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (workitems.Detail, error) {
		return scanItem(row)
	})
	return items, postgres.Classify(err)
}

// AuthorizeForeman verifies the coordinating session against the frozen assignment.
func (db *Queries) AuthorizeForeman(ctx context.Context, id workitems.ID) error {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	var s workitems.Session
	err = conn.QueryRow(ctx, `
SELECT
    expert_id,
    agent_id,
    session_id,
    prepared_revision
FROM work_item_experts
WHERE work_item_id = @item
  AND is_foreman
  AND session_id IS NOT NULL
`,
		pgx.StrictNamedArgs{"item": id}).Scan(&s.ExpertID, &s.AgentID, &s.SessionID, &s.PreparedRevision)
	if err != nil {
		return postgres.Classify(err)
	}
	return workitems.RequireForeman(ctx, s)
}

// GetOpenForemanSession returns the destination session or an empty string after closure.
func (db *Queries) GetOpenForemanSession(ctx context.Context, id workitems.ID) (string, error) {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return "", postgres.Classify(err)
	}
	var session string
	err = conn.QueryRow(ctx, `
		SELECT CASE WHEN w.status IN (@open, @pending) THEN e.session_id ELSE '' END
		FROM work_items w JOIN work_item_experts e ON e.work_item_id = w.id
		WHERE w.id = @item AND e.is_foreman AND e.session_id IS NOT NULL`,
		pgx.StrictNamedArgs{"item": id, "open": workitems.StatusOpen, "pending": workitems.StatusPending}).Scan(&session)
	return session, postgres.Classify(err)
}

// ListSessions returns the bound conversations, including those on closed items.
func (db *Queries) ListSessions(ctx context.Context, id workitems.ID) ([]string, error) {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return nil, postgres.Classify(err)
	}
	rows, err := conn.Query(ctx, `
		SELECT session_id FROM work_item_experts
		WHERE work_item_id = @item AND session_id IS NOT NULL`, pgx.StrictNamedArgs{"item": id})
	if err != nil {
		return nil, postgres.Classify(err)
	}
	sessions, err := pgx.CollectRows(rows, pgx.RowTo[string])
	return sessions, postgres.Classify(err)
}

// ListExperts returns the saved delegates in expert ID order.
func (db *Queries) ListExperts(ctx context.Context, id workitems.ID) ([]workitems.Expert, error) {
	if err := db.AuthorizeForeman(ctx, id); err != nil {
		return nil, postgres.Classify(err)
	}
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return nil, postgres.Classify(err)
	}
	rows, err := conn.Query(ctx, `
		SELECT expert_id, description FROM work_item_experts
		WHERE work_item_id = @item AND NOT is_foreman
		ORDER BY expert_id COLLATE "C"`, pgx.StrictNamedArgs{"item": id})
	if err != nil {
		return nil, postgres.Classify(err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (workitems.Expert, error) {
		var e workitems.Expert
		err := row.Scan(&e.ID, &e.Description)
		return e, err
	})
	return items, postgres.Classify(err)
}

func (db *Queries) authorizeMember(ctx context.Context, id workitems.ID) error {
	actor, ok := actors.FromContext(ctx)
	if !ok || actor.Agent == nil {
		return nil
	}
	b, err := db.FindByContext(ctx, actor.Agent.SessionID)
	if errors.Is(err, apperr.ErrNotFound) {
		return apperr.ErrInvalid
	}
	if err != nil {
		return err
	}
	return b.RequireMember(ctx, id)
}

// ConversationWorkItemID resolves the calling agent's retained assignment.
func (db *Queries) ConversationWorkItemID(ctx context.Context, session string) (workitems.ID, error) {
	b, err := db.FindByContext(ctx, session)
	if err != nil {
		return "", postgres.Classify(err)
	}
	return b.WorkItemID, nil
}

const conversationBindingQuery = `
SELECT
    work_item_id,
    expert_id,
    agent_id,
    session_id,
    prepared_revision,
    is_foreman
FROM work_item_experts
`

func scanBinding(row pgx.Row) (workitems.ConversationBinding, error) {
	var b workitems.ConversationBinding
	err := row.Scan(&b.WorkItemID, &b.ExpertID, &b.AgentID, &b.SessionID, &b.PreparedRevision, &b.IsForeman)
	return b, err
}

// FindByContext reads one binding, including on closed items.
func (db *Queries) FindByContext(ctx context.Context, session string) (workitems.ConversationBinding, error) {
	var b workitems.ConversationBinding
	if !workitems.ValidSessionID(session) {
		return b, apperr.ErrInvalid
	}
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return b, postgres.Classify(err)
	}
	b, err = scanBinding(conn.QueryRow(ctx, conversationBindingQuery+"WHERE session_id = @session", pgx.StrictNamedArgs{"session": session}))
	if err != nil {
		return b, postgres.Classify(err)
	}
	return b, b.RequireMember(ctx, b.WorkItemID)
}

// ListByWorkItem returns visible sessions with the foreman first.
func (db *Queries) ListByWorkItem(ctx context.Context, id workitems.ID) ([]workitems.ConversationBinding, error) {
	if err := db.authorizeMember(ctx, id); err != nil {
		return nil, postgres.Classify(err)
	}
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return nil, postgres.Classify(err)
	}
	rows, err := conn.Query(ctx, conversationBindingQuery+`
WHERE work_item_id = @item
  AND session_id IS NOT NULL
ORDER BY
    is_foreman DESC,
    expert_id COLLATE "C"
`, pgx.StrictNamedArgs{"item": id})
	if err != nil {
		return nil, postgres.Classify(err)
	}
	bindings, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (workitems.ConversationBinding, error) {
		return scanBinding(row)
	})
	if err != nil {
		return nil, postgres.Classify(err)
	}
	if len(bindings) == 0 || !bindings[0].IsForeman {
		return nil, apperr.ErrNotFound
	}
	return bindings, nil
}
