package api

import (
	"context"
	"slices"

	"github.com/ember-workbench/briquettes/internal/operations"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

func (s *restServer) ListRepositoryWorkflows(ctx context.Context, request wire.ListRepositoryWorkflowsRequestObject) (wire.ListRepositoryWorkflowsResponseObject, error) {
	if s.config.Catalog == nil {
		return wire.ListRepositoryWorkflows503JSONResponse{ServiceUnavailableJSONResponse: wire.ServiceUnavailableJSONResponse{Error: historyUnavailableMessage}}, nil
	}
	r, ok := s.config.Catalog.Repository(request.RepositoryId)
	if !ok {
		return wire.ListRepositoryWorkflows404JSONResponse{RunNotFoundJSONResponse: wire.RunNotFoundJSONResponse{Error: "repository not configured"}}, nil
	}
	result := wire.ListRepositoryWorkflows200JSONResponse{Items: []wire.ConfiguredWorkflow{}}
	ids := make([]string, 0, len(r.Workflows))
	for id := range r.Workflows {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		binding := r.Workflows[id]
		d, _ := s.config.Catalog.Template(binding.Template)
		inputs := map[string]wire.WorkflowInput{}
		for key, input := range d.Inputs {
			if key == operations.FieldRepository || key == operations.FieldBaseBranch {
				continue
			}
			inputs[key] = wire.WorkflowInput{Type: input.Type, Required: input.Required, Default: input.Default, Description: optionalDescription(input.Description)}
		}
		result.Items = append(result.Items, wire.ConfiguredWorkflow{Id: id, Template: binding.Template, Inputs: inputs, Description: optionalDescription(d.Description)})
	}
	return result, nil
}

func optionalDescription(description string) *string {
	if description == "" {
		return nil
	}
	return &description
}
