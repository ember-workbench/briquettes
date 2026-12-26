package server

import (
	"context"
	"errors"
	"log/slog"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

func auditAction(ctx context.Context, action, target string, err error) {
	if _, ok := actors.FromContext(ctx); !ok {
		return
	}
	outcome := "accepted"
	if err != nil {
		outcome = "failed"
	}
	if !workitems.ID(target).Valid() {
		target = ""
	}
	slog.InfoContext(ctx, "user action", "action", action, "target", target, "outcome", outcome)
}

// CreateWorkItem creates an item and returns its saved state and Foreman assignment.
func (h *handlers) CreateWorkItem(ctx context.Context, r briquettesapi.CreateWorkItemRequestObject) (briquettesapi.CreateWorkItemResponseObject, error) {
	if _, ok := actors.FromContext(ctx); !ok {
		return briquettesapi.CreateWorkItem401JSONResponse{Code: unauthorizedCode, Message: "Sign in to continue."}, nil
	}
	if r.Body == nil {
		return nil, apperr.ErrInvalid
	}
	requestID, err := workitems.ParseRequestID(r.Body.RequestID)
	if err != nil {
		return nil, err
	}
	id, err := h.options.Commands.CreateWorkItem(ctx, workitems.CreateRequest{
		RequestID:  requestID,
		Repository: r.Body.Repository, Title: r.Body.Title, Description: r.Body.Description,
	})
	auditAction(ctx, "create_work_item", string(id), err)
	var invalid *workitems.SelectionError
	if errors.As(err, &invalid) {
		return briquettesapi.CreateWorkItem400JSONResponse{Code: errorCodeInvalidRequest, Message: invalid.Error()}, nil
	}
	if errors.Is(err, workitems.ErrCreationConflict) {
		return briquettesapi.CreateWorkItem409JSONResponse{Code: errorCodeCreationConflict, Message: "This request ID already belongs to a different work item."}, nil
	}
	if err != nil {
		return nil, err
	}
	item, err := h.options.Queries.GetWorkItem(ctx, id)
	if err != nil {
		return nil, err
	}
	return briquettesapi.CreateWorkItem201JSONResponse{
		Headers: briquettesapi.CreateWorkItem201ResponseHeaders{Location: workItemsPath + "/" + item.ID},
		Body:    workItemResponse(item),
	}, nil
}

// FindWorkItems returns all retained items without public filters or pagination.
func (h *handlers) FindWorkItems(ctx context.Context, _ briquettesapi.FindWorkItemsRequestObject) (briquettesapi.FindWorkItemsResponseObject, error) {
	items, err := h.options.Queries.FindWorkItems(ctx)
	if err != nil {
		return nil, err
	}
	result := briquettesapi.FindWorkItems200JSONResponse{Items: make([]briquettesapi.WorkItem, len(items))}
	for i, item := range items {
		result.Items[i] = workItemResponse(item)
	}
	return result, nil
}

// GetWorkItem translates current or retained item state into the wire contract.
func (h *handlers) GetWorkItem(ctx context.Context, r briquettesapi.GetWorkItemRequestObject) (briquettesapi.GetWorkItemResponseObject, error) {
	ctx = logging.Enrich(ctx, slog.String(logging.WorkItemID, r.ID))
	id, err := workitems.ParseID(r.ID)
	if err != nil {
		return nil, err
	}
	item, err := h.options.Queries.GetWorkItem(ctx, id)
	if errors.Is(err, apperr.ErrNotFound) || err == nil && item.Foreman.SessionID == "" {
		return briquettesapi.GetWorkItem404JSONResponse{Code: errorCodeNotFound, Message: workItemNotFoundMessage}, nil
	}
	if err != nil {
		return nil, err
	}
	return briquettesapi.GetWorkItem200JSONResponse(workItemResponse(item)), nil
}

// CompleteWorkItem records completion for the authenticated Workspace user.
func (h *handlers) CompleteWorkItem(ctx context.Context, request briquettesapi.CompleteWorkItemRequestObject) (briquettesapi.CompleteWorkItemResponseObject, error) {
	id, err := workitems.ParseID(request.ID)
	if err != nil {
		return nil, err
	}
	ctx = logging.Enrich(ctx, slog.String(logging.WorkItemID, request.ID))
	err = h.options.Commands.CompleteFromWorkspace(ctx, id, closureSummary(request.Body))
	auditAction(ctx, "complete_work_item", request.ID, err)
	if err != nil {
		return nil, err
	}
	return briquettesapi.CompleteWorkItem200JSONResponse{Status: briquettesapi.CompleteWorkItem200JSONResponseBodyStatusCompleted}, nil
}

func closureSummary(body *briquettesapi.WorkItemClosure) string {
	if body != nil && body.Summary != nil {
		return *body.Summary
	}
	return ""
}

// CancelWorkItem requests graceful cancellation, preserving the retained record.
func (h *handlers) CancelWorkItem(ctx context.Context, r briquettesapi.CancelWorkItemRequestObject) (briquettesapi.CancelWorkItemResponseObject, error) {
	id, err := workitems.ParseID(r.ID)
	if err != nil {
		return nil, err
	}
	ctx = logging.Enrich(ctx, slog.String(logging.WorkItemID, r.ID))
	err = h.options.Commands.CancelWorkItem(ctx, id, closureSummary(r.Body))
	auditAction(ctx, "cancel_work_item", r.ID, err)
	if err != nil {
		return nil, err
	}
	return briquettesapi.CancelWorkItem202JSONResponse{Status: briquettesapi.CancellationRequested}, nil
}

func workItemResponse(item workitems.Detail) briquettesapi.WorkItem {
	result := briquettesapi.WorkItem{
		ID: item.ID, Title: item.Title, Description: item.Description,
		Status: briquettesapi.WorkItemStatus(item.Status), Team: optional(item.Team),
		Summary: optional(item.Summary), CancellationRequested: optional(item.CancellationRequested),
		Repository: briquettesapi.Repository{ID: item.Repository.ID, Name: item.Repository.Name, URL: item.Repository.URL, BaseBranch: item.Repository.BaseBranch},
		Foreman:    briquettesapi.Foreman{ExpertID: item.Foreman.ExpertID, SessionID: optional(item.Foreman.SessionID)},
		Experts:    make(map[string]briquettesapi.ExpertSession, len(item.Experts)),
	}
	if item.StatusReason != nil {
		reason := briquettesapi.WorkItemStatusReason(*item.StatusReason)
		result.StatusReason = &reason
	}
	for name, session := range item.Experts {
		refs := make([]briquettesapi.DelegationRef, len(session.Delegations))
		for i, ref := range session.Delegations {
			refs[i] = briquettesapi.DelegationRef(ref)
		}
		result.Experts[name] = briquettesapi.ExpertSession{SessionID: session.SessionID, Delegations: refs}
	}
	result.SandboxTemplate = briquettesapi.SandboxTemplateAssignment{ID: item.SandboxTemplate.ID, Name: item.SandboxTemplate.Name}
	if box := item.Sandbox; box != nil {
		result.Sandbox = &briquettesapi.Sandbox{Status: briquettesapi.SandboxStatus(box.Status), ExpiresAt: box.ExpiresAt, Error: optional(box.Error)}
	}
	return result
}
