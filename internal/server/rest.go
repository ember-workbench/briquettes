package server

import (
	"context"
	"errors"
	"log/slog"

	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

// SubmitWorkItem translates a validated REST submission into an application call
// and returns acceptance without waiting for agent execution.
func (h *handlers) SubmitWorkItem(ctx context.Context, r briquettesapi.SubmitWorkItemRequestObject) (briquettesapi.SubmitWorkItemResponseObject, error) {
	if r.Body == nil {
		return briquettesapi.SubmitWorkItem400JSONResponse{BadRequestJSONResponse: briquettesapi.BadRequestJSONResponse(applicationError(workitems.ErrInvalid))}, nil
	}
	submission := workitems.Submission{Title: r.Body.Title, Description: r.Body.Description, Repository: r.Body.Repository}
	if err := workitems.ValidateSubmission(submission); err != nil {
		return briquettesapi.SubmitWorkItem400JSONResponse{BadRequestJSONResponse: briquettesapi.BadRequestJSONResponse(applicationError(err))}, nil
	}
	id, err := h.service.Submit(ctx, submission)
	if errors.Is(err, workitems.ErrInvalid) {
		return briquettesapi.SubmitWorkItem400JSONResponse{BadRequestJSONResponse: briquettesapi.BadRequestJSONResponse(applicationError(err))}, nil
	}
	if err != nil {
		return briquettesapi.SubmitWorkItem503JSONResponse{UnavailableJSONResponse: briquettesapi.UnavailableJSONResponse(applicationError(err))}, nil
	}
	return briquettesapi.SubmitWorkItem202JSONResponse{WorkItemID: id}, nil
}

// GetWorkItem returns the public work-item representation or a transport-safe error.
func (h *handlers) GetWorkItem(ctx context.Context, r briquettesapi.GetWorkItemRequestObject) (briquettesapi.GetWorkItemResponseObject, error) {
	ctx = logging.Enrich(ctx, slog.String(logging.WorkItemID, r.ID))
	item, err := h.service.Get(ctx, r.ID)
	if errors.Is(err, workitems.ErrNotFound) {
		return briquettesapi.GetWorkItem404JSONResponse{NotFoundJSONResponse: briquettesapi.NotFoundJSONResponse(applicationError(err))}, nil
	}
	if err != nil {
		return briquettesapi.GetWorkItem503JSONResponse{UnavailableJSONResponse: briquettesapi.UnavailableJSONResponse(applicationError(err))}, nil
	}
	return briquettesapi.GetWorkItem200JSONResponse(toWire(item)), nil
}

func toWire(item workitems.WorkItem) briquettesapi.WorkItem {
	result := briquettesapi.WorkItem{ID: item.ID, Title: item.Title, Description: item.Description, Repository: briquettesapi.Repository{Name: item.Repository.Name, URL: item.Repository.URL, BaseBranch: item.Repository.BaseBranch}, Status: briquettesapi.WorkItemStatus(item.Status), Delegations: make([]briquettesapi.Delegation, 0, len(item.Delegations))}
	if item.Summary != "" {
		summary := item.Summary
		result.Summary = &summary
	}
	for _, entry := range item.Delegations {
		d := briquettesapi.Delegation{ID: entry.ID, InvocationID: entry.InvocationID, Agent: entry.Agent, Instructions: entry.Instructions, Status: briquettesapi.DelegationStatus(entry.Status)}
		if entry.Result != nil {
			d.Result = &briquettesapi.Report{Summary: entry.Result.Summary}
		}
		result.Delegations = append(result.Delegations, d)
	}
	return result
}
