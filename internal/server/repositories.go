package server

import (
	"context"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/repositories"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

// ListRepositories returns all retained repository observations.
func (h *handlers) ListRepositories(ctx context.Context, _ briquettesapi.ListRepositoriesRequestObject) (briquettesapi.ListRepositoriesResponseObject, error) {
	if h.options.Catalog == nil {
		return nil, apperr.ErrUnavailable
	}
	items, err := h.options.Catalog.List(ctx)
	if err != nil {
		return nil, err
	}
	result := briquettesapi.ListRepositories200JSONResponse{Repositories: make([]briquettesapi.RepositoryOption, len(items))}
	for i, r := range items {
		result.Repositories[i] = repositoryResponse(r)
	}
	return result, nil
}

// AssignRepository changes one repository assignment and returns its current version.
func (h *handlers) AssignRepository(ctx context.Context, req briquettesapi.AssignRepositoryRequestObject) (briquettesapi.AssignRepositoryResponseObject, error) {
	if h.options.Catalog == nil {
		return nil, apperr.ErrUnavailable
	}
	version, err := expectedVersion(req.Params.IfMatch)
	if err != nil || req.Body == nil {
		return nil, apperr.ErrInvalid
	}
	if err := h.options.Catalog.Assign(ctx, req.ID, req.Body.TeamID, version); err != nil {
		return nil, err
	}
	r, err := h.options.Catalog.Get(ctx, req.ID)
	if err != nil {
		return nil, err
	}
	return briquettesapi.AssignRepository200JSONResponse{Body: repositoryResponse(r), Headers: briquettesapi.AssignRepository200ResponseHeaders{ETag: etag(r.AssignmentVersion)}}, nil
}

func repositoryResponse(r repositories.Repository) briquettesapi.RepositoryOption {
	return briquettesapi.RepositoryOption{ID: r.ID, Name: r.Name, URL: r.URL, DefaultBranch: r.DefaultBranch, Archived: r.Archived, Available: r.Available, AssignmentVersion: r.AssignmentVersion, TeamID: r.TeamID, TeamName: optional(r.TeamName)}
}
