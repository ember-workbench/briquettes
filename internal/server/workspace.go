package server

import (
	"context"
	"fmt"
	"io/fs"
	"net/http"
	"path"

	"github.com/ember-workbench/veneer/go/veneer"

	"github.com/ember-workbench/briquettes/internal/webui"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

func (h *handlers) workspaceHandler(files fs.FS, endpoint string) (http.Handler, error) {
	if endpoint == "" {
		return webui.New(files), nil
	}
	return webui.NewVeneer(files, endpoint, h.workspaceReads().load)
}

type workspaceRead struct {
	key string
	get func(context.Context) (any, error)
}

type workspaceReads struct {
	host    *handlers
	sidebar workspaceRead
	agents  workspaceRead
	pages   map[string][]workspaceRead
}

func (h *handlers) workspaceReads() workspaceReads {
	work := pageRead("work", h.FindWorkItems, briquettesapi.FindWorkItemsRequestObject{})
	teams := pageRead("teams", h.ListTeams, briquettesapi.ListTeamsRequestObject{})
	agents := pageRead("agents", h.ListAgents, briquettesapi.ListAgentsRequestObject{
		Params: briquettesapi.ListAgentsParams{Archived: new(true)},
	})
	repos := pageRead("repositories", h.ListRepositories, briquettesapi.ListRepositoriesRequestObject{})
	templates := pageRead("sandboxTemplates", h.ListSandboxTemplates, briquettesapi.ListSandboxTemplatesRequestObject{})
	return workspaceReads{
		host:    h,
		sidebar: work,
		agents:  agents,
		pages: map[string][]workspaceRead{
			"/work-items/new": {repos, teams},
			"/agents":         {agents},
			"/teams":          {teams, agents},
			"/repositories":   {repos, teams, templates},
		},
	}
}

// Reuse each REST read so the render receives the same projection and filters as the browser.
func pageRead[Request, Response any](key string, read func(context.Context, Request) (Response, error), request Request) workspaceRead {
	return workspaceRead{key, func(ctx context.Context) (any, error) {
		return read(ctx, request)
	}}
}

func (reads workspaceReads) load(ctx context.Context, urlPath string) (veneer.Props, error) {
	detail, page, err := reads.page(path.Clean(urlPath))
	if err != nil {
		return nil, err
	}
	data := make(veneer.Props)
	if detail.ID != "" {
		data["detailRoute"] = detail
	}
	for _, read := range append([]workspaceRead{reads.sidebar}, page...) {
		value, err := read.get(ctx)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", read.key, err)
		}
		data[read.key] = value
	}
	if item, ok := data["item"].(briquettesapi.GetWorkItem200JSONResponse); ok && detail.ContextID == "" {
		data["laneConversations"] = reads.host.workspaceLanes(ctx, item)
	}
	return data, nil
}

func (reads workspaceReads) page(path string) (workspaceDetailRoute, []workspaceRead, error) {
	if page, ok := reads.pages[path]; ok {
		return workspaceDetailRoute{}, page, nil
	}
	return reads.detail(path)
}
