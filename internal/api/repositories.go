package api

import (
	"context"
	"net/http"

	"github.com/ember-workbench/briquettes/internal/history"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

func (s *restServer) ListRepositories(ctx context.Context, request wire.ListRepositoriesRequestObject) (wire.ListRepositoriesResponseObject, error) {
	if s.config.History == nil || s.config.History.Queries == nil {
		return unavailableHistory(), nil
	}
	page, err := s.config.History.Queries.Repositories(ctx, history.RepositoryFilter{After: valueOf(request.Params.Cursor), Limit: valueOf(request.Params.Limit)})
	if err != nil {
		return historyFailureFor(ctx, err), nil
	}
	return wire.ListRepositories200JSONResponse{Items: page.Items, NextCursor: page.NextCursor}, nil
}

func (f historyFailure) VisitListRepositoriesResponse(w http.ResponseWriter) error { return f.write(w) }
