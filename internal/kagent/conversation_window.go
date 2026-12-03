package kagent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"time"

	"github.com/ember-workbench/briquettes/internal/conversations"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const (
	historyReadTimeout     = 30 * time.Second
	pageTaskContentLimit   = 32 << 10
	activeTaskContentLimit = 2 << 10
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
		return cursor, workitems.ErrInvalid
	}
	return cursor, nil
}

type windowValue[T any] struct {
	value T
	start string
}

// latestWindow scans metadata only, retaining a fixed-size tail. Refresh cursors
// start before that tail, so recurring reads do not re-scan old history. Older
// cursors select the tail before a known record without downloading transcripts.
func latestWindow[T any](ctx context.Context, token string, list func(context.Context, string) ([]T, string, error), identity func(T) string) ([]T, string, string, error) {
	cursor, err := decodeConversationCursor(token)
	if err != nil {
		return nil, "", "", err
	}
	start := cursor.Start
	if cursor.Before != "" {
		start = ""
	}
	window := []windowValue[T]{}
	dropped := start != ""
	found := cursor.Before == ""
	stop := false
	for !stop {
		if err := ctx.Err(); err != nil {
			return nil, "", "", err
		}
		values, next, err := list(ctx, start)
		if err != nil {
			return nil, "", "", err
		}
		if len(values) > conversations.PageSize || next != "" && next == start {
			return nil, "", "", workitems.ErrUnavailable
		}
		for _, value := range values {
			id := identity(value)
			if id == "" {
				return nil, "", "", workitems.ErrUnavailable
			}
			if cursor.Before != "" && id == cursor.Before {
				found = true
				stop = true
				break
			}
			window = append(window, windowValue[T]{value: value, start: start})
			if len(window) > conversations.PageSize {
				window = window[1:]
				dropped = true
			}
		}
		if next == "" {
			break
		}
		start = next
	}
	if !found {
		return nil, "", "", workitems.ErrInvalid
	}
	out := make([]T, 0, len(window))
	for _, value := range window {
		out = append(out, value.value)
	}
	older := ""
	refresh := encodeConversationCursor(conversationCursor{})
	if len(window) > 0 {
		refresh = encodeConversationCursor(conversationCursor{Start: window[0].start})
		if dropped {
			older = encodeConversationCursor(conversationCursor{Before: identity(window[0].value)})
		}
	}
	return out, older, refresh, nil
}
