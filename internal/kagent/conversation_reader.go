package kagent

import (
	"context"
	"errors"
	"fmt"

	"github.com/a2aproject/a2a-go/v2/a2a"
	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/conversations"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

// ConversationProvider adapts native session and A2A operations to operator reads.
// Its creator owns Client; Foreman is immutable for its lifetime.
type ConversationProvider struct {
	Client  *Client
	Foreman config.AgentRef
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
		return fmt.Errorf("conversation resource: %w", workitems.ErrNotFound)
	}
	if status.Code(err) == codes.InvalidArgument || errors.Is(err, a2a.ErrInvalidParams) || errors.Is(err, a2a.ErrInvalidRequest) || errors.Is(err, a2a.ErrUnsupportedOperation) {
		return fmt.Errorf("agent request: %w", workitems.ErrInvalid)
	}
	return fmt.Errorf("conversation provider: %w", errors.Join(workitems.ErrUnavailable, err))
}
func sessionSummary(s *apiv1.Session) conversations.Conversation {
	result := conversations.Conversation{ID: s.GetId(), Name: s.GetName(), Role: conversations.RoleForeman}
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
func (p *ConversationProvider) isForeman(s *apiv1.Session) bool {
	ref := s.GetAgent().GetRef()
	return ref.GetNamespace() == p.Foreman.Namespace && ref.GetName() == p.Foreman.Name
}

// List returns the most recently created foreman sessions, with older/refresh cursors.
func (p *ConversationProvider) List(ctx context.Context, token string) (conversations.Collection, error) {
	ctx, cancel := context.WithTimeout(ctx, historyReadTimeout)
	defer cancel()
	values, older, refresh, err := latestWindow(ctx, token, func(ctx context.Context, native string) ([]*apiv1.Session, string, error) {
		page, err := p.Client.api.Session.ListSessions(ctx, &apiv1.ListSessionsRequest{AllCreators: true, Agent: &apiv1.ResourceReference{Namespace: p.Foreman.Namespace, Name: p.Foreman.Name}, Page: &apiv1.PageRequest{Limit: conversations.PageSize, PageToken: native}})
		if err != nil {
			return nil, "", conversationError(err)
		}
		return page.GetSessions(), page.GetPage().GetNextPageToken(), nil
	}, func(s *apiv1.Session) string {
		if !p.isForeman(s) {
			return ""
		}
		return s.GetId()
	})
	out := conversations.Collection{Items: []conversations.Conversation{}, NextPageToken: older, RefreshPageToken: refresh}
	if err != nil {
		return out, err
	}
	for i := len(values) - 1; i >= 0; i-- {
		out.Items = append(out.Items, sessionSummary(values[i]))
	}
	return out, nil
}

// Create creates a foreman session, safely retryable with equal request ID/name.
func (p *ConversationProvider) Create(ctx context.Context, id, name string) (conversations.Conversation, error) {
	r, err := p.Client.api.Session.CreateSession(ctx, &apiv1.CreateSessionRequest{RequestId: id, Name: name, Agent: &apiv1.ResourceReference{Namespace: p.Foreman.Namespace, Name: p.Foreman.Name}})
	if err != nil {
		return conversations.Conversation{}, conversationError(err)
	}
	s := r.GetSession()
	if s.GetId() == "" || !p.isForeman(s) {
		return conversations.Conversation{}, workitems.ErrUnavailable
	}
	return sessionSummary(s), nil
}

// Session reads pinned provenance used by the application to enforce scope.
func (p *ConversationProvider) Session(ctx context.Context, id string) (conversations.Conversation, bool, error) {
	r, err := p.Client.api.Session.GetSession(ctx, &apiv1.GetSessionRequest{SessionId: id})
	if err != nil {
		return conversations.Conversation{}, false, conversationError(err)
	}
	s := r.GetSession()
	if s.GetId() != id {
		return conversations.Conversation{}, false, workitems.ErrUnavailable
	}
	return sessionSummary(s), p.isForeman(s), nil
}

// History returns the latest bounded task window from ascending native pages.
// Metadata scans are separate from bounded content reads; long history and one
// oversized task do not make every conversation read fail.
func (p *ConversationProvider) History(ctx context.Context, id, token string) (conversations.History, error) {
	ctx, cancel := context.WithTimeout(ctx, historyReadTimeout)
	defer cancel()
	c, err := p.Client.gateway.A2A.ForSession(ctx, id)
	if err != nil {
		return conversations.History{}, conversationError(err)
	}
	defer c.Destroy()
	none := 0
	values, older, refresh, err := latestWindow(ctx, token, func(ctx context.Context, native string) ([]*a2a.Task, string, error) {
		page, err := c.ListTasks(ctx, &a2a.ListTasksRequest{ContextID: id, PageSize: conversations.PageSize, PageToken: native, HistoryLength: &none, IncludeArtifacts: false})
		if err != nil {
			return nil, "", conversationError(err)
		}
		if page == nil {
			return nil, "", workitems.ErrUnavailable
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
		raw, readErr := c.GetTask(ctx, &a2a.GetTaskRequest{ID: summary.ID, HistoryLength: &length})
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
			return out, workitems.ErrUnavailable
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
			page, err := c.ListTasks(ctx, &a2a.ListTasksRequest{ContextID: id, Status: state, PageSize: conversations.PageSize, HistoryLength: &none, IncludeArtifacts: false})
			if err != nil {
				return out, conversationError(err)
			}
			if page == nil || len(page.Tasks) > conversations.PageSize {
				return out, workitems.ErrUnavailable
			}
			if page.NextPageToken != "" {
				out.ActiveIncomplete = true
			}
			for _, summary := range page.Tasks {
				if summary == nil || summary.ContextID != id {
					return out, workitems.ErrUnavailable
				}
				if loaded[summary.ID] || summary.Status.State != state {
					continue
				}
				loaded[summary.ID] = true
				raw, err := c.GetTask(ctx, &a2a.GetTaskRequest{ID: summary.ID, HistoryLength: &length})
				if err != nil {
					if ctx.Err() != nil {
						return out, ctx.Err()
					}
					raw = summary
				}
				if raw == nil || raw.ID != summary.ID || raw.ContextID != id {
					return out, workitems.ErrUnavailable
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
func (p *ConversationProvider) TaskView(ctx context.Context, id, taskID string) (conversations.TaskView, error) {
	c, err := p.Client.gateway.A2A.ForSession(ctx, id)
	if err != nil {
		return conversations.TaskView{}, conversationError(err)
	}
	defer c.Destroy()
	length := conversations.HistoryLength
	raw, err := c.GetTask(ctx, &a2a.GetTaskRequest{ID: a2a.TaskID(taskID), HistoryLength: &length})
	if err != nil {
		return conversations.TaskView{}, conversationError(err)
	}
	if raw == nil || raw.ContextID != id || string(raw.ID) != taskID {
		return conversations.TaskView{}, workitems.ErrInvalid
	}
	return conversationTask(raw)
}
