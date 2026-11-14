package server

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/ember-workbench/briquettes/internal/coordination"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

// NotifyInvocation accepts an A2A task-status callback as a correlation hint.
// It signals the owning workflow; callback content is never treated as a trusted
// agent result. The workflow fetches that result separately.
func (h *handlers) NotifyInvocation(ctx context.Context, r briquettesapi.NotifyInvocationRequestObject) (briquettesapi.NotifyInvocationResponseObject, error) {
	var notification a2a.StreamResponse
	body, err := json.Marshal(r.Body)
	if err == nil {
		err = json.Unmarshal(body, &notification)
	}
	update, ok := notification.Event.(*a2a.TaskStatusUpdateEvent)
	if err != nil || !ok || update == nil || update.TaskID == "" || update.ContextID == "" || !workitems.ValidID(r.ID) || !workitems.ValidID(r.Invocation) {
		return briquettesapi.NotifyInvocation400JSONResponse{BadRequestJSONResponse: briquettesapi.BadRequestJSONResponse(applicationError(workitems.ErrInvalid))}, nil
	}
	err = h.service.Notify(ctx, r.ID, coordination.Notification{InvocationID: r.Invocation, TaskID: string(update.TaskID), ContextID: update.ContextID})
	switch {
	case errors.Is(err, workitems.ErrInvalid):
		return briquettesapi.NotifyInvocation400JSONResponse{BadRequestJSONResponse: briquettesapi.BadRequestJSONResponse(applicationError(err))}, nil
	case errors.Is(err, workitems.ErrNotFound):
		return briquettesapi.NotifyInvocation404JSONResponse{NotFoundJSONResponse: briquettesapi.NotFoundJSONResponse(applicationError(err))}, nil
	case err != nil:
		return briquettesapi.NotifyInvocation503JSONResponse{UnavailableJSONResponse: briquettesapi.UnavailableJSONResponse(applicationError(err))}, nil
	default:
		return briquettesapi.NotifyInvocation204Response{}, nil
	}
}
