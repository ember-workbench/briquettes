package kagent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/conversations"
)

const (
	historyReadTimeout = 30 * time.Second
)

type conversationCursor struct {
	Before string `json:"before,omitempty"`
	Start  string `json:"start,omitempty"`
}

func encodeConversationCursor(value conversationCursor) string {
	body, _ := json.Marshal(value)
	return base64.RawURLEncoding.EncodeToString(body)
}
func decodeConversationCursor(token string) (conversationCursor, error) {
	var cursor conversationCursor
	if token == "" {
		return cursor, nil
	}
	body, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || json.Unmarshal(body, &cursor) != nil || len(cursor.Start) > conversations.PageTokenLimit || len(cursor.Before) > conversations.PageTokenLimit {
		return cursor, apperr.ErrInvalid
	}
	return cursor, nil
}

type windowTask struct {
	task  *a2a.Task
	id    string
	start string
}

// latestWindow scans metadata only, retaining a fixed-size tail. Refresh cursors
// start before that tail, so recurring reads do not re-scan old history. Older
// cursors select the tail before a known record without downloading transcripts.
func (h historySession) latestWindow(ctx context.Context, token string) ([]*a2a.Task, string, string, error) {
	cursor, err := decodeConversationCursor(token)
	if err != nil {
		return nil, "", "", err
	}
	start := cursor.Start
	if cursor.Before != "" {
		start = ""
	}
	window := historyWindow{dropped: start != ""}
	for {
		if err := ctx.Err(); err != nil {
			return nil, "", "", err
		}
		tasks, next, err := h.listPage(ctx, start)
		if err != nil {
			return nil, "", "", err
		}
		if next != "" && next == start {
			return nil, "", "", apperr.ErrUnavailable
		}
		found, err := window.addPage(h, tasks, cursor.Before, start)
		if err != nil {
			return nil, "", "", err
		}
		if found || next == "" && cursor.Before == "" {
			out, older, refresh := window.result()
			return out, older, refresh, nil
		}
		if next == "" {
			return nil, "", "", apperr.ErrInvalid
		}
		start = next
	}
}

type historyWindow struct {
	tasks   []windowTask
	dropped bool
}

func (w *historyWindow) addPage(h historySession, tasks []*a2a.Task, before, start string) (bool, error) {
	if len(tasks) > conversations.PageSize {
		return false, apperr.ErrUnavailable
	}
	for _, task := range tasks {
		id := h.identity(task)
		if id == "" {
			return false, apperr.ErrUnavailable
		}
		if id == before {
			return true, nil
		}
		w.tasks = append(w.tasks, windowTask{task: task, id: id, start: start})
		if len(w.tasks) > conversations.PageSize {
			w.tasks = w.tasks[1:]
			w.dropped = true
		}
	}
	return false, nil
}

func (w *historyWindow) result() ([]*a2a.Task, string, string) {
	out := make([]*a2a.Task, 0, len(w.tasks))
	for _, entry := range w.tasks {
		out = append(out, entry.task)
	}
	var older string
	var refresh conversationCursor
	if len(w.tasks) > 0 {
		refresh.Start = w.tasks[0].start
		if w.dropped {
			older = encodeConversationCursor(conversationCursor{Before: w.tasks[0].id})
		}
	}
	return out, older, encodeConversationCursor(refresh)
}
