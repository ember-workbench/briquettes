package server

import (
	"context"
	"fmt"
	"io/fs"
	"net/http"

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
	sidebar workspaceRead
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
		sidebar: work,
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

func (reads workspaceReads) load(ctx context.Context, path string) (veneer.Props, error) {
	data := make(veneer.Props)
	for _, read := range append([]workspaceRead{reads.sidebar}, reads.pages[path]...) {
		value, err := read.get(ctx)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", read.key, err)
		}
		data[read.key] = value
	}
	return data, nil
}
