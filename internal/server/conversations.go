package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

// WorkCanceler requests application cancellation without bypassing cleanup.
type WorkCanceler interface {
	CancelWorkItem(context.Context, string) error
}

type operatorError struct {
	status int
	body   briquettesapi.Error
}

func operatorFailure(ctx context.Context, err error) operatorError {
	status := http.StatusServiceUnavailable
	if errors.Is(err, workitems.ErrInvalid) {
		status = http.StatusBadRequest
	}
	if errors.Is(err, workitems.ErrNotFound) {
		status = http.StatusNotFound
	}
	logApplicationError(ctx, err)
	body := applicationError(err)
	if status == http.StatusNotFound {
		body.Message = "Resource not found."
	}
	return operatorError{status: status, body: body}
}
func (e operatorError) write(w http.ResponseWriter) error {
	w.Header().Set(headerContentType, jsonContentType)
	w.WriteHeader(e.status)
	return json.NewEncoder(w).Encode(e.body)
}
func (e operatorError) VisitListConversationsResponse(w http.ResponseWriter) error { return e.write(w) }
func (e operatorError) VisitCreateConversationResponse(w http.ResponseWriter) error {
	return e.write(w)
}
func (e operatorError) VisitGetConversationResponse(w http.ResponseWriter) error { return e.write(w) }
func (e operatorError) VisitCancelWorkItemResponse(w http.ResponseWriter) error  { return e.write(w) }
func wireValue[T any](value any) (T, error) {
	var result T
	body, err := json.Marshal(value)
	if err == nil {
		err = json.Unmarshal(body, &result)
	}
	return result, err
}
func token(value *briquettesapi.PageToken) string {
	if value == nil {
		return ""
	}
	return *value
}

// ListConversations returns one bounded page from the configured foreman agent.
func (h *handlers) ListConversations(ctx context.Context, r briquettesapi.ListConversationsRequestObject) (briquettesapi.ListConversationsResponseObject, error) {
	if h.options.Conversations == nil {
		return operatorFailure(ctx, workitems.ErrUnavailable), nil
	}
	page, err := h.options.Conversations.List(ctx, token(r.Params.PageToken))
	if err != nil {
		return operatorFailure(ctx, err), nil
	}
	v, err := wireValue[briquettesapi.ConversationCollection](page)
	return briquettesapi.ListConversations200JSONResponse(v), err
}

// CreateConversation allocates a foreman conversation independently of work creation.
func (h *handlers) CreateConversation(ctx context.Context, r briquettesapi.CreateConversationRequestObject) (briquettesapi.CreateConversationResponseObject, error) {
	if h.options.Conversations == nil {
		return operatorFailure(ctx, workitems.ErrUnavailable), nil
	}
	if r.Body == nil {
		return operatorFailure(ctx, workitems.ErrInvalid), nil
	}
	c, err := h.options.Conversations.Create(ctx, r.Body.RequestID, r.Body.Name)
	target := c.ID
	if target == "" {
		target = r.Body.RequestID
	}
	auditOperator(ctx, "create_conversation", target, err)
	if err != nil {
		return operatorFailure(ctx, err), nil
	}
	v, err := wireValue[briquettesapi.Conversation](c)
	return briquettesapi.CreateConversation201JSONResponse(v), err
}

// GetConversation returns canonical history after resolving its work-item scope.
func (h *handlers) GetConversation(ctx context.Context, r briquettesapi.GetConversationRequestObject) (briquettesapi.GetConversationResponseObject, error) {
	if workitems.ValidID(r.ID) {
		ctx = logging.Enrich(ctx, slog.String(logging.ContextID, r.ID))
	}
	if h.options.Conversations == nil {
		return operatorFailure(ctx, workitems.ErrUnavailable), nil
	}
	c, err := h.options.Conversations.Get(ctx, r.ID, token(r.Params.PageToken), itemHint(r.Params.WorkItemID))
	if err != nil {
		return operatorFailure(ctx, err), nil
	}
	v, err := wireValue[briquettesapi.ConversationDetail](c)
	return briquettesapi.GetConversation200JSONResponse(v), err
}

// CancelWorkItem requests graceful cancellation, preserving the retained record.
func (h *handlers) CancelWorkItem(ctx context.Context, r briquettesapi.CancelWorkItemRequestObject) (briquettesapi.CancelWorkItemResponseObject, error) {
	if workitems.ValidID(r.ID) {
		ctx = logging.Enrich(ctx, slog.String(logging.WorkItemID, r.ID))
	}
	if h.options.Canceler == nil {
		return operatorFailure(ctx, workitems.ErrUnavailable), nil
	}
	err := h.options.Canceler.CancelWorkItem(ctx, r.ID)
	auditOperator(ctx, "cancel_work_item", r.ID, err)
	if err != nil {
		return operatorFailure(ctx, err), nil
	}
	return briquettesapi.CancelWorkItem202JSONResponse{Status: briquettesapi.CancellationRequested}, nil
}

func (e operatorError) VisitGetTaskViewResponse(w http.ResponseWriter) error {
	return e.write(w)
}

// GetTaskView retrieves one scoped task independently of pagination.
func (h *handlers) GetTaskView(ctx context.Context, r briquettesapi.GetTaskViewRequestObject) (briquettesapi.GetTaskViewResponseObject, error) {
	if workitems.ValidID(r.ID) {
		ctx = logging.Enrich(ctx, slog.String(logging.ContextID, r.ID))
	}
	if h.options.Conversations == nil {
		return operatorFailure(ctx, workitems.ErrUnavailable), nil
	}
	task, err := h.options.Conversations.GetTaskView(ctx, r.ID, r.TaskID, itemHint(r.Params.WorkItemID))
	if err != nil {
		return operatorFailure(ctx, err), nil
	}
	v, err := wireValue[briquettesapi.TaskView](task)
	return briquettesapi.GetTaskView200JSONResponse(v), err
}

func itemHint(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
