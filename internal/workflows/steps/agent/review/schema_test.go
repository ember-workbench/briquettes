package review

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
)

func TestResponseSchema(t *testing.T) {
	var document any
	require.NoError(t, json.Unmarshal(ResponseSchema(), &document))
	object := document.(map[string]any)
	require.NotContains(t, object, "anyOf")
	properties := object["properties"].(map[string]any)
	required := object["required"].([]any)
	require.Len(t, required, len(properties))
	for name := range properties {
		require.Contains(t, required, name)
	}
	compiler := jsonschema.NewCompiler()
	require.NoError(t, compiler.AddResource("https://schemas.example/agent.json", document))
	schema, err := compiler.Compile("https://schemas.example/agent.json")
	require.NoError(t, err)
	success := map[string]any{"code": "approved", "summary": "Done", "feedback": "", "commit_title": "fix: task"}
	require.NoError(t, schema.Validate(success))
	for _, code := range []string{"blocked", "failed", "unknown"} {
		invalid := maps.Clone(success)
		invalid["code"] = code
		require.Error(t, schema.Validate(invalid), "code=%s", code)
	}
	success["code"] = "changes_requested"
	success["feedback"] = "Fix the handler"
	require.NoError(t, schema.Validate(success))
	for _, approved := range []any{true, false, nil} {
		invalid := maps.Clone(success)
		invalid["approved"] = approved
		require.Error(t, schema.Validate(invalid))
	}
	for field, value := range map[string]any{"summary": "", "extra": true} {
		invalid := maps.Clone(success)
		invalid[field] = value
		require.Error(t, schema.Validate(invalid), "%s=%v", field, value)
	}
	for name := range properties {
		invalid := maps.Clone(success)
		delete(invalid, name)
		require.Error(t, schema.Validate(invalid), "missing %s", name)
	}
}
