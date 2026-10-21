package factoryapi

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/require"
)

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
	require.Equal(t, []string{"CancelJob", "DownloadArtifact", "GetHealth", "GetJob", "GetServiceInfo", "SubmitJob"}, operations)
	require.Equal(t, "3.1.0", embedded.OpenAPI)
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
