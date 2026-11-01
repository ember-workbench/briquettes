package factoryapi

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestPendingOperationsUseApplicationFields(t *testing.T) {
	spec, err := GetSwagger()
	if err != nil {
		t.Fatal(err)
	}
	detail := spec.Components.Schemas["ExecutionDetail"].Value
	require.Contains(t, detail.Required, "pending_operations")
	require.Equal(t, "#/components/schemas/PendingOperation", detail.Properties["pending_operations"].Value.Items.Ref)
	pending := spec.Components.Schemas["PendingOperation"].Value
	require.Contains(t, pending.Required, "visit_id")
	require.Contains(t, pending.Required, "operation")
	require.NotContains(t, pending.Properties, "temporal_execution_id")
	require.NotContains(t, pending.Properties, "activity_id")
	require.NotContains(t, pending.Properties, "activity_type")
	require.NotContains(t, spec.Components.Schemas, "TemporalExecution")
	require.NotContains(t, spec.Components.Schemas, "PendingActivitySnapshot")
	require.NotContains(t, spec.Components.Schemas["ActivityAttempt"].Value.Properties, "activity_id")
	require.NotContains(t, spec.Components.Schemas["ActivityAttempt"].Value.Properties, "activity_type")
}

func TestConfiguredSubmissionContract(t *testing.T) {
	spec, err := openapi3.NewLoader().LoadFromFile("../../api/openapi.yaml")
	require.NoError(t, err)
	require.Contains(t, spec.Components.Schemas["ExecutionRequest"].Value.Required, "repository")
	submit := spec.Paths.Find("/api/executions").Post
	require.NotNil(t, submit.Security)
	require.Empty(t, *submit.Security)
	require.NotNil(t, spec.Paths.Find("/api/repositories/{repository_id}/workflows"))
}

func TestOpenAPIContract(t *testing.T) {
	authored, err := openapi3.NewLoader().LoadFromFile("../../api/openapi.yaml")
	require.NoError(t, err)
	require.NoError(t, authored.Validate(context.Background()))
	embedded, err := GetSpec()
	require.NoError(t, err)
	require.NoError(t, embedded.Validate(context.Background()))
	authoredJSON, err := json.Marshal(authored)
	require.NoError(t, err)
	embeddedJSON, err := json.Marshal(embedded)
	require.NoError(t, err)
	require.JSONEq(t, string(authoredJSON), string(embeddedJSON))
	var operations []string
	for _, path := range embedded.Paths.Map() {
		for _, operation := range path.Operations() {
			operations = append(operations, operation.OperationID)
		}
	}
	slices.Sort(operations)
	require.Equal(t, []string{"CancelExecution", "DownloadArtifact", "GetExecution", "GetExecutionDetail", "GetExecutionEvents", "GetHealth", "GetServiceInfo", "GetSourceRecord", "IngestEvents", "ListExecutions", "ListRepositories", "ListRepositoryWorkflows", "StreamExecutionEvents", "SubmitExecution", "UploadArtifact"}, operations)
	require.Equal(t, "3.0.3", embedded.OpenAPI)
}

func TestOpenAPI30NullableFields(t *testing.T) {
	// Decode type as a scalar, as OpenAPI 3.0 consumers such as Agentgateway do.
	var contract struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]struct {
					Type     string `yaml:"type"`
					Nullable bool   `yaml:"nullable"`
				} `yaml:"properties"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	source, err := os.ReadFile("../../api/openapi.yaml")
	require.NoError(t, err)
	require.NoError(t, yaml.Unmarshal(source, &contract))
	for _, field := range []struct{ schema, property, kind string }{
		{"ExecutionRequest", "execution_id", "string"},
		{"ExecutionResult", "visits", "array"},
		{"StepResult", "exports", "object"},
	} {
		t.Run(field.schema+"/"+field.property, func(t *testing.T) {
			property := contract.Components.Schemas[field.schema].Properties[field.property]
			require.Equal(t, field.kind, property.Type)
			require.True(t, property.Nullable)
		})
	}
}

func TestHistoryContract(t *testing.T) {
	spec, err := GetSpec()
	require.NoError(t, err)
	ingest := spec.Paths.Find("/api/events")
	require.NotNil(t, ingest)
	require.Equal(t, "IngestEvents", ingest.Post.OperationID)
	require.Equal(t, openapi3.SecurityRequirements{{"APIBearer": []string{}}}, spec.Security)
	require.Equal(t, "http", spec.Components.SecuritySchemes["APIBearer"].Value.Type)
	require.Equal(t, "bearer", spec.Components.SecuritySchemes["APIBearer"].Value.Scheme)
	stream := spec.Paths.Find("/api/executions/{id}/events/stream")
	require.NotNil(t, stream)
	streamResponse := stream.Get.Responses.Status(200).Value
	require.Contains(t, streamResponse.Content, "text/event-stream")
	require.True(t, streamResponse.Content["text/event-stream"].Schema.Value.Type.Includes("string"))
	eventSchema, err := json.Marshal(streamResponse.Extensions["x-event-schemas"])
	require.NoError(t, err)
	require.JSONEq(t, `{"execution-state":{"$ref":"#/components/schemas/ExecutionDetail"},"agent-output":{"$ref":"#/components/schemas/Event"}}`, string(eventSchema))
	require.Contains(t, spec.Components.Schemas["ExecutionDetail"].Value.Required, "execution")
	require.Contains(t, spec.Components.Schemas["ExecutionDetail"].Value.Properties, "current_visit_id")
	recordBody := spec.Components.Schemas["SourceBody"].Value
	require.Equal(t, "byte", recordBody.Properties["inline"].Value.Format)
	require.Contains(t, recordBody.Properties, "artifact")
	page := spec.Components.Schemas["EventPage"].Value
	require.True(t, page.Properties["next_cursor"].Value.Type.Includes("string"))
}

func TestJSONValuePreservesPrecision(t *testing.T) {
	const original = `{"outcome":"completed","exports":{"nested":{"number":9007199254740993},"nil":null}}`
	var result StepResult
	require.NoError(t, json.Unmarshal([]byte(original), &result))
	encoded, err := json.Marshal(result)
	require.NoError(t, err)
	require.Contains(t, string(encoded), "9007199254740993")
	require.JSONEq(t, original, string(encoded))
}

func TestServiceAuthenticationContract(t *testing.T) {
	spec, err := GetSpec()
	require.NoError(t, err)
	for _, item := range spec.Paths.Map() {
		for method, operation := range item.Operations() {
			if method == "GET" || operation.OperationID == "SubmitExecution" {
				require.NotNil(t, operation.Security)
				require.Empty(t, *operation.Security)
				continue
			}
			require.Nil(t, operation.Security, operation.OperationID)
			require.NotNil(t, operation.Responses.Status(401), operation.OperationID)
			require.NotNil(t, operation.Responses.Status(503), operation.OperationID)
		}
	}
}
