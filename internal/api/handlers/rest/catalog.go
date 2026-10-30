package rest

import (
	"context"
	"errors"

	catalogservice "github.com/ember-workbench/briquettes/internal/api/services/catalog"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

// ListRepositoryWorkflows maps configured user-input declarations into REST wire types.
func (s *restServer) ListRepositoryWorkflows(ctx context.Context, request wire.ListRepositoryWorkflowsRequestObject) (wire.ListRepositoryWorkflowsResponseObject, error) {
	workflows, err := s.config.Catalog.Workflows(ctx, request.RepositoryId)
	if errors.Is(err, catalogservice.ErrUnavailable) {
		return wire.ListRepositoryWorkflows503JSONResponse{Error: historyUnavailableMessage}, nil
	}
	if errors.Is(err, catalogservice.ErrNotFound) {
		return wire.ListRepositoryWorkflows404JSONResponse{Error: "repository not configured"}, nil
	}
	if err != nil {
		return nil, err
	}
	result := wire.ListRepositoryWorkflows200JSONResponse{Items: []wire.ConfiguredWorkflow{}}
	for _, w := range workflows {
		inputs := map[string]wire.WorkflowInput{}
		for key, input := range w.Inputs {
			inputs[key] = wire.WorkflowInput{Type: input.Type, Required: input.Required, Default: input.Default, Description: optionalDescription(input.Description)}
		}
		result.Items = append(result.Items, wire.ConfiguredWorkflow{Id: w.ID, Template: w.Template, Inputs: inputs, Description: optionalDescription(w.Description)})
	}
	return result, nil
}
func optionalDescription(description string) *string {
	if description == "" {
		return nil
	}
	return &description
}
