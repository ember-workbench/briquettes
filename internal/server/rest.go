package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

// FindWorkItems returns all retained items without public filters or pagination.
func (h *handlers) FindWorkItems(ctx context.Context, _ briquettesapi.FindWorkItemsRequestObject) (briquettesapi.FindWorkItemsResponseObject, error) {
	items, err := h.service.FindWorkItems(ctx)
	if err != nil {
		logApplicationError(ctx, err)
		return briquettesapi.FindWorkItems503JSONResponse{UnavailableJSONResponse: briquettesapi.UnavailableJSONResponse(applicationError(err))}, nil
	}
	result := briquettesapi.WorkItemCollection{Items: make([]briquettesapi.WorkItem, 0, len(items))}
	for _, item := range items {
		wire, err := toWire(item)
		if err != nil {
			return nil, err
		}
		result.Items = append(result.Items, wire)
	}
	return briquettesapi.FindWorkItems200JSONResponse(result), nil
}

// GetWorkItem translates current or retained item state into the wire contract.
func (h *handlers) GetWorkItem(ctx context.Context, r briquettesapi.GetWorkItemRequestObject) (briquettesapi.GetWorkItemResponseObject, error) {
	ctx = logging.Enrich(ctx, slog.String(logging.WorkItemID, r.ID))
	item, err := h.service.GetWorkItem(ctx, r.ID)
	switch {
	case errors.Is(err, workitems.ErrInvalid):
		return briquettesapi.GetWorkItem400JSONResponse{BadRequestJSONResponse: briquettesapi.BadRequestJSONResponse(applicationError(err))}, nil
	case errors.Is(err, workitems.ErrNotFound):
		return briquettesapi.GetWorkItem404JSONResponse{NotFoundJSONResponse: briquettesapi.NotFoundJSONResponse(applicationError(err))}, nil
	case err != nil:
		logApplicationError(ctx, err)
		return briquettesapi.GetWorkItem503JSONResponse{UnavailableJSONResponse: briquettesapi.UnavailableJSONResponse(applicationError(err))}, nil
	}
	wire, err := toWire(item)
	return briquettesapi.GetWorkItem200JSONResponse(wire), err
}

func toWire(item workitems.WorkItem) (briquettesapi.WorkItem, error) {
	// JSON names are the explicit boundary: generated wire models never enter domain code.
	var wire briquettesapi.WorkItem
	body, err := json.Marshal(item)
	if err != nil {
		return wire, err
	}
	err = json.Unmarshal(body, &wire)
	return wire, err
}
