package briquettescli

import (
	"fmt"
	"strings"
	"sync"

	"github.com/getkin/kin-openapi/openapi3"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

var embeddedSpec = sync.OnceValues(wire.GetSpec)

// These identifiers bind CLI actions to generated API operations, rather than
// duplicating HTTP routes, parameter descriptions or schema limits in the CLI.
var commandOperations = map[string]string{
	"version":          "GetServiceInfo",
	"repository list":  "ListRepositories",
	"workflow list":    "ListRepositoryWorkflows",
	"workflow get":     "ListRepositoryWorkflows",
	"execution start":  "SubmitExecution",
	"execution list":   "ListExecutions",
	"execution get":    "GetExecution",
	"execution wait":   "GetExecution",
	"execution detail": "GetExecutionDetail",
	"execution cancel": "CancelExecution",
	"execution events": "GetExecutionEvents",
	"execution stream": "StreamExecutionEvents",
}

func apiOperation(command string) (*openapi3.Operation, string, error) {
	spec, err := embeddedSpec()
	if err != nil {
		return nil, "", fmt.Errorf("load embedded API contract: %w", err)
	}
	for path, item := range spec.Paths.Map() {
		for method, operation := range item.Operations() {
			if operation.OperationID == commandOperations[command] {
				return operation, method + " " + path, nil
			}
		}
	}
	return nil, "", fmt.Errorf("missing API operation for command %q", command)
}

func apiHelp(command string) (string, error) {
	if _, ok := commandOperations[command]; !ok {
		return "", nil
	}
	operation, route, err := apiOperation(command)
	if err != nil {
		return "", err
	}
	var text strings.Builder
	fmt.Fprintf(&text, "API: %s\n%s", route, operation.Summary)
	if operation.Description != "" {
		fmt.Fprintf(&text, "\n%s", strings.TrimSpace(operation.Description))
	}
	return text.String(), nil
}

func apiParameterHelp(command, name, fallback string) string {
	operation, _, err := apiOperation(command)
	if err != nil {
		return fallback
	}
	for _, reference := range operation.Parameters {
		parameter := reference.Value
		if parameter == nil || parameter.Name != name {
			continue
		}
		text := parameter.Description
		if text == "" {
			text = fallback
		}
		if parameter.Schema != nil && parameter.Schema.Value != nil {
			schema := parameter.Schema.Value
			if schema.Min != nil {
				text += fmt.Sprintf(" Minimum: %g.", *schema.Min)
			}
			if schema.Max != nil {
				text += fmt.Sprintf(" Maximum: %g.", *schema.Max)
			}
			if schema.Default != nil {
				text += fmt.Sprintf(" API default: %v.", schema.Default)
			}
		}
		return text
	}
	return fallback
}

func validateAPIParameter(command, name string, value any) error {
	operation, _, err := apiOperation(command)
	if err != nil {
		return err
	}
	for _, reference := range operation.Parameters {
		parameter := reference.Value
		if parameter != nil && parameter.Name == name && parameter.Schema != nil && parameter.Schema.Value != nil {
			return parameter.Schema.Value.VisitJSON(value)
		}
	}
	return fmt.Errorf("missing API parameter %q", name)
}
