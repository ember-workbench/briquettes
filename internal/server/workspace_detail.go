package server

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

const workspaceLaneReadLimit = 4

// The browser uses the URL parameters to assign each initial read to its query.
type workspaceDetailRoute struct {
	ID        string `json:"id"`
	ContextID string `json:"contextId,omitempty"`
	TaskID    string `json:"taskId,omitempty"`
}

func (reads workspaceReads) detail(path string) (workspaceDetailRoute, []workspaceRead, error) {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(parts) < 2 {
		return workspaceDetailRoute{}, nil, nil
	}
	if parts[0] == "work-items" {
		route, ok := workItemDetailRoute(parts)
		if !ok {
			return workspaceDetailRoute{}, nil, nil
		}
		return route, reads.host.workItemDetailReads(route), nil
	}
	return reads.catalogueDetail(parts)
}

func (reads workspaceReads) catalogueDetail(parts []string) (workspaceDetailRoute, []workspaceRead, error) {
	if len(parts) != 2 || (parts[0] != "agents" && parts[0] != "teams") {
		return workspaceDetailRoute{}, nil, nil
	}
	id, err := uuid.Parse(parts[1])
	if err != nil {
		return workspaceDetailRoute{}, nil, apperr.ErrInvalid
	}
	route := workspaceDetailRoute{ID: parts[1]}
	if parts[0] == "agents" {
		return route, []workspaceRead{pageRead("agent", reads.host.GetAgent, briquettesapi.GetAgentRequestObject{ID: id})}, nil
	}
	team := pageRead("team", reads.host.workspaceTeam, briquettesapi.GetTeamRequestObject{ID: id})
	return route, []workspaceRead{team, reads.agents}, nil
}

func workItemDetailRoute(parts []string) (workspaceDetailRoute, bool) {
	route := workspaceDetailRoute{ID: parts[1]}
	if len(parts) == 2 {
		return route, true
	}
	if (len(parts) != 4 && len(parts) != 6) || parts[2] != "conversations" {
		return workspaceDetailRoute{}, false
	}
	route.ContextID = parts[3]
	if len(parts) == 4 {
		return route, true
	}
	if parts[4] != "turns" {
		return workspaceDetailRoute{}, false
	}
	route.TaskID = parts[5]
	return route, true
}

func (h *handlers) workItemDetailReads(route workspaceDetailRoute) []workspaceRead {
	reads := []workspaceRead{pageRead("item", h.workspaceItem, briquettesapi.GetWorkItemRequestObject{ID: route.ID})}
	if route.ContextID != "" {
		reads = append(reads, pageRead("conversation", h.GetWorkItemConversation, briquettesapi.GetWorkItemConversationRequestObject{
			ID: route.ID, ContextID: route.ContextID,
		}))
	}
	if route.TaskID != "" {
		reads = append(reads, pageRead("task", h.workspaceTask, briquettesapi.GetWorkItemTaskViewRequestObject{
			ID: route.ID, ContextID: route.ContextID, TaskID: route.TaskID,
		}))
	}
	return reads
}

func (h *handlers) workspaceItem(ctx context.Context, request briquettesapi.GetWorkItemRequestObject) (briquettesapi.GetWorkItem200JSONResponse, error) {
	result, err := h.GetWorkItem(ctx, request)
	if err != nil {
		return briquettesapi.GetWorkItem200JSONResponse{}, err
	}
	if item, ok := result.(briquettesapi.GetWorkItem200JSONResponse); ok {
		return item, nil
	}
	return briquettesapi.GetWorkItem200JSONResponse{}, apperr.ErrNotFound
}

func (h *handlers) workspaceTeam(ctx context.Context, request briquettesapi.GetTeamRequestObject) (briquettesapi.Team, error) {
	result, err := h.GetTeam(ctx, request)
	if err != nil {
		return briquettesapi.Team{}, err
	}
	return result.(briquettesapi.GetTeam200JSONResponse).Body, nil
}

func (h *handlers) workspaceTask(ctx context.Context, request briquettesapi.GetWorkItemTaskViewRequestObject) (briquettesapi.GetWorkItemTaskViewResponseObject, error) {
	task, err := h.GetWorkItemTaskView(ctx, request)
	if errors.Is(err, apperr.ErrNotFound) {
		// A missing turn does not prevent a render of its conversation.
		return nil, nil
	}
	return task, err
}

func laneContexts(item briquettesapi.GetWorkItem200JSONResponse) map[string]struct{} {
	ids := make(map[string]struct{}, len(item.Experts)+1)
	switch workitems.Status(item.Status) {
	case workitems.StatusPending, workitems.StatusFailed:
	default:
		if item.Foreman.SessionID != nil {
			ids[*item.Foreman.SessionID] = struct{}{}
		}
	}
	for _, expert := range item.Experts {
		ids[expert.SessionID] = struct{}{}
	}
	delete(ids, "")
	return ids
}

// Each lane uses one authorized history page. The browser loads any lane that missed the deadline.
func (h *handlers) workspaceLanes(ctx context.Context, item briquettesapi.GetWorkItem200JSONResponse) map[string]briquettesapi.GetWorkItemConversationResponseObject {
	pages := make(map[string]briquettesapi.GetWorkItemConversationResponseObject)
	var lock sync.Mutex
	var reads errgroup.Group
	reads.SetLimit(workspaceLaneReadLimit)
	for id := range laneContexts(item) {
		if ctx.Err() != nil {
			break
		}
		reads.Go(func() error {
			page, err := h.GetWorkItemConversation(ctx, briquettesapi.GetWorkItemConversationRequestObject{ID: item.ID, ContextID: id})
			if err == nil {
				lock.Lock()
				pages[id] = page
				lock.Unlock()
			}
			return nil
		})
	}
	_ = reads.Wait()
	return pages
}
