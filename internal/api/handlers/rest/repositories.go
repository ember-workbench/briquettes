package rest

import (
	"context"
	"errors"
	"net/http"

	catalogservice "github.com/ember-workbench/briquettes/internal/api/services/catalog"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

// ListRepositories maps the catalog service's page into the REST contract.
func (s *restServer) ListRepositories(ctx context.Context, request wire.ListRepositoriesRequestObject) (wire.ListRepositoriesResponseObject, error) {
	page, err := s.config.Catalog.Repositories(ctx, catalogservice.Filter{After: valueOf(request.Params.Cursor), Limit: valueOf(request.Params.Limit)})
	if errors.Is(err, catalogservice.ErrUnavailable) {
		return unavailableEvents(), nil
	}
	if errors.Is(err, catalogservice.ErrInvalid) {
		return wire.ListRepositories400JSONResponse{Error: err.Error()}, nil
	}
	if err != nil {
		return nil, err
	}
	result := wire.ListRepositories200JSONResponse{Items: []wire.ConfiguredRepository{}, NextCursor: page.NextCursor}
	for _, r := range page.Items {
		result.Items = append(result.Items, wire.ConfiguredRepository{ID: r.ID, URL: r.URL, BaseBranch: r.BaseBranch, Workflows: r.Workflows})
	}
	return result, nil
}

// VisitListRepositoriesResponse writes the generated repository-list error response.
func (f eventFailure) VisitListRepositoriesResponse(w http.ResponseWriter) error { return f.write(w) }
