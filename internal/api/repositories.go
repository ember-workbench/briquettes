package api

import (
	"context"
	"net/http"
	"slices"

	"github.com/ember-workbench/briquettes/internal/history"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

func (s *restServer) ListRepositories(ctx context.Context, request wire.ListRepositoriesRequestObject) (wire.ListRepositoriesResponseObject, error) {
	if s.config.Catalog == nil {
		return unavailableHistory(), nil
	}
	limit := valueOf(request.Params.Limit)
	if limit == 0 {
		limit = history.DefaultPageSize
	}
	result := wire.ListRepositories200JSONResponse{Items: []wire.ConfiguredRepository{}}
	for _, r := range s.config.Catalog.Repositories() {
		if r.ID <= valueOf(request.Params.Cursor) {
			continue
		}
		if len(result.Items) == limit {
			result.NextCursor = result.Items[len(result.Items)-1].Id
			break
		}
		workflows := make([]string, 0, len(r.Workflows))
		for id := range r.Workflows {
			workflows = append(workflows, id)
		}
		slices.Sort(workflows)
		result.Items = append(result.Items, wire.ConfiguredRepository{Id: r.ID, Url: r.URL, BaseBranch: r.BaseBranch, Workflows: workflows})
	}
	return result, nil
}

func (f historyFailure) VisitListRepositoriesResponse(w http.ResponseWriter) error { return f.write(w) }
