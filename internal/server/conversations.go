package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/ember-workbench/briquettes/internal/conversations"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

// WorkCanceler requests application cancellation without bypassing cleanup.
type WorkCanceler interface {
	CancelWorkItem(context.Context, string) error
}

// Options supplies the operator workspace's separately owned dependencies.
type Options struct {
	Conversations *conversations.Service
	Canceler      WorkCanceler
	UI            http.Handler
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
	if status == http.StatusServiceUnavailable {
		slog.ErrorContext(ctx, "operator API operation failed", logging.Error, err)
	}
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
func (e operatorError) VisitSendConversationMessageResponse(w http.ResponseWriter) error {
	return e.write(w)
}
func (e operatorError) VisitObserveConversationMessageResponse(w http.ResponseWriter) error {
	return e.write(w)
}
func (e operatorError) VisitCancelWorkItemResponse(w http.ResponseWriter) error { return e.write(w) }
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
	if err != nil {
		return operatorFailure(ctx, err), nil
	}
	v, err := wireValue[briquettesapi.Conversation](c)
	return briquettesapi.CreateConversation201JSONResponse(v), err
}

// GetConversation returns canonical history after resolving its work-item scope.
func (h *handlers) GetConversation(ctx context.Context, r briquettesapi.GetConversationRequestObject) (briquettesapi.GetConversationResponseObject, error) {
	if workitems.ValidID(r.ID) {
		ctx = logging.Enrich(ctx, slog.String(logging.ConversationID, r.ID))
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

// SendConversationMessage returns acceptance, never an inferred completion.
func (h *handlers) SendConversationMessage(ctx context.Context, r briquettesapi.SendConversationMessageRequestObject) (briquettesapi.SendConversationMessageResponseObject, error) {
	if workitems.ValidID(r.ID) {
		ctx = logging.Enrich(ctx, slog.String(logging.ConversationID, r.ID))
	}
	if h.options.Conversations == nil {
		return operatorFailure(ctx, workitems.ErrUnavailable), nil
	}
	if r.Body == nil {
		return operatorFailure(ctx, workitems.ErrInvalid), nil
	}
	input := conversations.SendRequest{RequestID: r.Body.RequestID, Text: r.Body.Text}
	if r.Body.Answer != nil {
		input.Answer = &conversations.QuestionAnswer{QuestionID: r.Body.Answer.QuestionID, Answers: r.Body.Answer.Answers}
	}
	if r.Body.InReplyTo != nil {
		input.ReplyTo = *r.Body.InReplyTo
	}
	task, err := h.options.Conversations.Send(ctx, r.ID, input, itemHint(r.Params.WorkItemID))
	if err != nil {
		return operatorFailure(ctx, err), nil
	}
	v, err := wireValue[briquettesapi.ConversationMessage](task)
	return briquettesapi.SendConversationMessage202JSONResponse(v), err
}

// ObserveConversationMessage observes A2A changes without owning agent execution.
func (h *handlers) ObserveConversationMessage(ctx context.Context, r briquettesapi.ObserveConversationMessageRequestObject) (briquettesapi.ObserveConversationMessageResponseObject, error) {
	if workitems.ValidID(r.ID) {
		ctx = logging.Enrich(ctx, slog.String(logging.ConversationID, r.ID))
	}
	if h.options.Conversations == nil {
		return operatorFailure(ctx, workitems.ErrUnavailable), nil
	}
	if err := h.options.Conversations.CheckMessage(ctx, r.ID, r.MessageID, itemHint(r.Params.WorkItemID)); err != nil {
		return operatorFailure(ctx, err), nil
	}
	return messageStream{ctx: ctx, service: h.options.Conversations, id: r.ID, message: r.MessageID, workItemID: itemHint(r.Params.WorkItemID)}, nil
}

// CancelWorkItem requests graceful cancellation, preserving the retained record.
func (h *handlers) CancelWorkItem(ctx context.Context, r briquettesapi.CancelWorkItemRequestObject) (briquettesapi.CancelWorkItemResponseObject, error) {
	if workitems.ValidID(r.ID) {
		ctx = logging.Enrich(ctx, slog.String(logging.WorkItemID, r.ID))
	}
	if h.options.Canceler == nil {
		return operatorFailure(ctx, workitems.ErrUnavailable), nil
	}
	if err := h.options.Canceler.CancelWorkItem(ctx, r.ID); err != nil {
		return operatorFailure(ctx, err), nil
	}
	return briquettesapi.CancelWorkItem202JSONResponse{Status: briquettesapi.CancellationRequested}, nil
}

func (e operatorError) VisitGetConversationMessageResponse(w http.ResponseWriter) error {
	return e.write(w)
}

// GetConversationMessage retrieves one scoped request independently of pagination.
func (h *handlers) GetConversationMessage(ctx context.Context, r briquettesapi.GetConversationMessageRequestObject) (briquettesapi.GetConversationMessageResponseObject, error) {
	if workitems.ValidID(r.ID) {
		ctx = logging.Enrich(ctx, slog.String(logging.ConversationID, r.ID))
	}
	if h.options.Conversations == nil {
		return operatorFailure(ctx, workitems.ErrUnavailable), nil
	}
	task, err := h.options.Conversations.GetMessage(ctx, r.ID, r.MessageID, itemHint(r.Params.WorkItemID))
	if err != nil {
		return operatorFailure(ctx, err), nil
	}
	v, err := wireValue[briquettesapi.ConversationMessage](task)
	return briquettesapi.GetConversationMessage200JSONResponse(v), err
}

func itemHint(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
