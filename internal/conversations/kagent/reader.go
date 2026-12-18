package kagent

import (
	"context"
	"errors"
	"fmt"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/kagent-dev/kagent/go/api/client"
	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/conversations"
)

// Reader projects provider conversations and tasks for the workspace.
type Reader struct {
	sessions *client.SessionClient
	agents   *client.A2AClient
}

// NewReader borrows both clients for metadata and transcript queries.
func NewReader(sessions *client.SessionClient, agents *client.A2AClient) *Reader {
	return &Reader{sessions: sessions, agents: agents}
}

func conversationError(err error) error {
	if err == nil {
		return nil
	}
	// gRPC status errors do not unwrap to context errors. Restore cancellation
	// classification at the provider boundary while retaining its diagnostic cause.
	if errors.Is(err, context.Canceled) || status.Code(err) == codes.Canceled {
		return fmt.Errorf("conversation provider: %w", errors.Join(context.Canceled, err))
	}
	if errors.Is(err, context.DeadlineExceeded) || status.Code(err) == codes.DeadlineExceeded {
		return fmt.Errorf("conversation provider: %w", errors.Join(context.DeadlineExceeded, err))
	}
	if status.Code(err) == codes.NotFound || errors.Is(err, a2a.ErrTaskNotFound) {
		return fmt.Errorf("conversation resource: %w", apperr.ErrNotFound)
	}
	if status.Code(err) == codes.InvalidArgument || errors.Is(err, a2a.ErrInvalidParams) || errors.Is(err, a2a.ErrInvalidRequest) || errors.Is(err, a2a.ErrUnsupportedOperation) {
		return fmt.Errorf("agent request: %w", apperr.ErrInvalid)
	}
	return fmt.Errorf("conversation provider: %w", errors.Join(apperr.ErrUnavailable, err))
}
func sessionSummary(s *apiv1.Session) conversations.Conversation {
	result := conversations.Conversation{ID: s.GetId(), Name: s.GetName()}
	if s.GetCreatedAt() != nil {
		v := s.GetCreatedAt().AsTime()
		result.CreatedAt = &v
	}
	if s.GetUpdatedAt() != nil {
		v := s.GetUpdatedAt().AsTime()
		result.UpdatedAt = &v
	}
	return result
}

// Session reads pinned provenance used by the application to enforce scope.
func (c *Reader) Session(ctx context.Context, id string) (conversations.Conversation, error) {
	r, err := c.sessions.GetSession(ctx, &apiv1.GetSessionRequest{SessionId: id})
	if err != nil {
		return conversations.Conversation{}, conversationError(err)
	}
	s := r.GetSession()
	if s.GetId() != id {
		return conversations.Conversation{}, apperr.ErrUnavailable
	}
	return sessionSummary(s), nil
}

// History returns the latest bounded task window from ascending native pages.
// Metadata scans are separate from bounded content reads; long history and one
// oversized task do not make every conversation read fail.
func (c *Reader) History(ctx context.Context, id, token string) (conversations.History, error) {
	ctx, cancel := context.WithTimeout(ctx, historyReadTimeout)
	defer cancel()
	session, err := c.agents.ForSession(ctx, id)
	if err != nil {
		return conversations.History{}, conversationError(err)
	}
	defer session.Destroy()
	none := 0
	values, older, refresh, err := latestWindow(ctx, token, func(ctx context.Context, native string) ([]*a2a.Task, string, error) {
		page, err := session.ListTasks(ctx, &a2a.ListTasksRequest{ContextID: id, PageSize: conversations.PageSize, PageToken: native, HistoryLength: &none, IncludeArtifacts: false})
		if err != nil {
			return nil, "", conversationError(err)
		}
		if page == nil {
			return nil, "", apperr.ErrUnavailable
		}
		return page.Tasks, page.NextPageToken, nil
	}, func(task *a2a.Task) string {
		if task == nil || task.ContextID != id {
			return ""
		}
		return string(task.ID)
	})
	out := conversations.History{Tasks: []conversations.TaskView{}, NextPageToken: older, RefreshPageToken: refresh}
	if err != nil {
		return out, err
	}
	length := conversations.HistoryLength
	for _, summary := range values {
		raw, readErr := session.GetTask(ctx, &a2a.GetTaskRequest{ID: summary.ID, HistoryLength: &length})
		if readErr != nil {
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			task, _ := conversationTask(summary)
			task.Entries = []conversations.Entry{}
			task.ContentError = "Task content could not be loaded. Open the task to retry."
			out.Tasks = append(out.Tasks, task)
			continue
		}
		if raw == nil || raw.ID != summary.ID || raw.ContextID != id {
			return out, apperr.ErrUnavailable
		}
		task, err := conversationTask(raw)
		if err != nil {
			return out, err
		}
		out.Tasks = append(out.Tasks, task)
	}
	cursor, _ := decodeConversationCursor(token)
	if cursor.Before == "" {
		loaded := map[a2a.TaskID]bool{}
		for _, task := range values {
			loaded[task.ID] = true
		}
		for _, state := range []a2a.TaskState{a2a.TaskStateSubmitted, a2a.TaskStateWorking, a2a.TaskStateInputRequired, a2a.TaskStateAuthRequired} {
			page, err := session.ListTasks(ctx, &a2a.ListTasksRequest{ContextID: id, Status: state, PageSize: conversations.PageSize, HistoryLength: &none, IncludeArtifacts: false})
			if err != nil {
				return out, conversationError(err)
			}
			if page == nil || len(page.Tasks) > conversations.PageSize {
				return out, apperr.ErrUnavailable
			}
			if page.NextPageToken != "" {
				out.ActiveIncomplete = true
			}
			for _, summary := range page.Tasks {
				if summary == nil || summary.ContextID != id {
					return out, apperr.ErrUnavailable
				}
				if loaded[summary.ID] || summary.Status.State != state {
					continue
				}
				loaded[summary.ID] = true
				raw, err := session.GetTask(ctx, &a2a.GetTaskRequest{ID: summary.ID, HistoryLength: &length})
				if err != nil {
					if ctx.Err() != nil {
						return out, ctx.Err()
					}
					raw = summary
				}
				if raw == nil || raw.ID != summary.ID || raw.ContextID != id {
					return out, apperr.ErrUnavailable
				}
				task, err := conversationTask(raw)
				if err != nil {
					return out, err
				}
				out.ActiveTasks = append(out.ActiveTasks, task)
			}
		}
	}
	return out, nil
}

// TaskView retrieves a transcript view and validates its native context binding.
func (c *Reader) TaskView(ctx context.Context, id, taskID string) (conversations.TaskView, error) {
	session, err := c.agents.ForSession(ctx, id)
	if err != nil {
		return conversations.TaskView{}, conversationError(err)
	}
	defer session.Destroy()
	length := conversations.HistoryLength
	raw, err := session.GetTask(ctx, &a2a.GetTaskRequest{ID: a2a.TaskID(taskID), HistoryLength: &length})
	if err != nil {
		return conversations.TaskView{}, conversationError(err)
	}
	if raw == nil || raw.ContextID != id || string(raw.ID) != taskID {
		return conversations.TaskView{}, apperr.ErrInvalid
	}
	return conversationTask(raw)
}
