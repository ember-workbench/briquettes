package server

import (
	"context"
	"log/slog"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/conversations"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

func token(value *briquettesapi.PageToken) string {
	if value == nil {
		return ""
	}
	return *value
}

// ListWorkItemConversations returns the conversations linked to the requested item.
func (h *handlers) ListWorkItemConversations(ctx context.Context, r briquettesapi.ListWorkItemConversationsRequestObject) (briquettesapi.ListWorkItemConversationsResponseObject, error) {
	if h.options.Conversations == nil {
		return nil, apperr.ErrUnavailable
	}
	itemID, err := workitems.ParseID(r.ID)
	if err != nil {
		return nil, err
	}
	page, err := h.options.Conversations.List(ctx, itemID)
	if err != nil {
		return nil, err
	}
	result := briquettesapi.ListWorkItemConversations200JSONResponse{Items: make([]briquettesapi.Conversation, len(page.Items))}
	for i, c := range page.Items {
		result.Items[i] = briquettesapi.Conversation{ID: c.ID, Name: c.Name, ExpertID: c.ExpertID, IsForeman: c.IsForeman, WorkItemID: optional(c.WorkItemID), CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
	}
	return result, nil
}

// GetWorkItemConversation reads a conversation after checking work-item membership.
func (h *handlers) GetWorkItemConversation(ctx context.Context, r briquettesapi.GetWorkItemConversationRequestObject) (briquettesapi.GetWorkItemConversationResponseObject, error) {
	ctx = logging.Enrich(ctx, slog.String(logging.ContextID, r.ContextID), slog.String(logging.WorkItemID, r.ID))
	if h.options.Conversations == nil {
		return nil, apperr.ErrUnavailable
	}
	itemID, err := workitems.ParseID(r.ID)
	if err != nil {
		return nil, err
	}
	contextID, err := conversations.ParseContextID(r.ContextID)
	if err != nil {
		return nil, err
	}
	conversation, err := h.options.Conversations.Get(ctx, contextID, token(r.Params.PageToken), itemID)
	if err != nil {
		return nil, err
	}
	return conversationResponse(conversation), nil
}

// GetWorkItemTaskView reads one turn within a work-item participant's context.
func (h *handlers) GetWorkItemTaskView(ctx context.Context, r briquettesapi.GetWorkItemTaskViewRequestObject) (briquettesapi.GetWorkItemTaskViewResponseObject, error) {
	ctx = logging.Enrich(ctx, slog.String(logging.ContextID, r.ContextID), slog.String(logging.WorkItemID, r.ID))
	if h.options.Conversations == nil {
		return nil, apperr.ErrUnavailable
	}
	itemID, err := workitems.ParseID(r.ID)
	if err != nil {
		return nil, err
	}
	contextID, err := conversations.ParseContextID(r.ContextID)
	if err != nil {
		return nil, err
	}
	task, err := h.options.Conversations.GetTaskView(ctx, contextID, r.TaskID, itemID)
	if err != nil {
		return nil, err
	}
	return briquettesapi.GetWorkItemTaskView200JSONResponse(taskResponse(task)), nil
}

func conversationResponse(detail conversations.Detail) briquettesapi.GetWorkItemConversation200JSONResponse {
	result := briquettesapi.GetWorkItemConversation200JSONResponse{
		ID: detail.ID, Name: detail.Name, ExpertID: detail.ExpertID, IsForeman: detail.IsForeman, WorkItemID: optional(detail.WorkItemID),
		CreatedAt: detail.CreatedAt, UpdatedAt: detail.UpdatedAt,
		ActiveIncomplete: optional(detail.ActiveIncomplete),
		NextPageToken:    optional(detail.NextPageToken), RefreshPageToken: optional(detail.RefreshPageToken),
		Tasks: taskResponses(detail.Tasks),
	}
	if len(detail.ActiveTasks) > 0 {
		active := taskResponses(detail.ActiveTasks)
		result.ActiveTasks = &active
	}
	return result
}

func taskResponses(tasks []conversations.TaskView) []briquettesapi.TaskView {
	result := make([]briquettesapi.TaskView, len(tasks))
	for i, task := range tasks {
		result[i] = taskResponse(task)
	}
	return result
}

func taskResponse(task conversations.TaskView) briquettesapi.TaskView {
	result := briquettesapi.TaskView{
		ID: task.ID, ContextID: task.ContextID, Status: briquettesapi.TaskViewStatus(task.Status),
		CreatedAt: task.CreatedAt, ContentError: optional(task.ContentError),
		ContentTruncated: optional(task.ContentTruncated), InputUnsupported: optional(task.InputUnsupported),
		Entries: make([]briquettesapi.TranscriptEntry, len(task.Entries)),
	}
	for i, entry := range task.Entries {
		result.Entries[i] = briquettesapi.TranscriptEntry{
			ID: entry.ID, Kind: entry.Kind, Role: entry.Role, Text: entry.Text, CreatedAt: entry.CreatedAt, ToolName: optional(entry.ToolName),
		}
	}
	if request := task.Question; request != nil {
		result.Question = questionResponse(*request)
	}
	return result
}

func questionResponse(request conversations.QuestionRequest) *briquettesapi.QuestionRequest {
	questions := make([]briquettesapi.Question, len(request.Questions))
	for i, question := range request.Questions {
		questions[i] = briquettesapi.Question{
			Text:     question.Text,
			Choices:  question.Choices,
			Multiple: question.Multiple,
		}
	}
	return &briquettesapi.QuestionRequest{ID: request.ID, Questions: questions}
}
