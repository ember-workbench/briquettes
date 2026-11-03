package briquettescli

import (
	"context"
	"fmt"
	"net/http"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

func (client *executionClient) workflows(ctx context.Context, repository string) (wire.WorkflowPage, error) {
	var page wire.WorkflowPage
	response, err := client.rest.ListRepositoryWorkflows(ctx, repository)
	if err != nil {
		return page, err
	}
	err = decodeRESTResponse(response, http.StatusOK, &page)
	return page, err
}

func findWorkflow(page wire.WorkflowPage, id string) (wire.ConfiguredWorkflow, error) {
	for _, workflow := range page.Items {
		if workflow.ID == id {
			return workflow, nil
		}
	}
	return wire.ConfiguredWorkflow{}, fmt.Errorf("workflow %q is not enabled for this repository; use mr workflow list", id)
}

func workflowInputs(workflow wire.ConfiguredWorkflow, inputs map[string]string) (map[string]string, error) {
	declarations := make(map[string]definition.InputDeclaration, len(workflow.Inputs))
	for name, input := range workflow.Inputs {
		declarations[name] = definition.InputDeclaration{Type: input.Type, Required: input.Required, Default: input.Default}
	}
	return definition.ValidateInputs(inputs, definition.Definition{Inputs: declarations})
}
