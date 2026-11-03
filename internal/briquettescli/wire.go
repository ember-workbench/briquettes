package briquettescli

import (
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

func toWireRequest(input startRequest) wire.ExecutionRequest {
	result := wire.ExecutionRequest{Repository: input.RepositoryID, Workflow: input.Workflow}
	if input.ID != "" {
		result.ExecutionID = &input.ID
	}
	if input.Inputs != nil {
		result.Inputs = make(map[string]string, len(input.Inputs))
		for key, value := range input.Inputs {
			result.Inputs[key] = value
		}
	}
	return result
}
