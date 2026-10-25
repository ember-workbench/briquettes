package agent

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
)

func TestResponseSchemasSupportFailureWithEmptySuccessFields(t *testing.T) {
	for _, contract := range []string{"implementation", "review", "report"} {
		t.Run(contract, func(t *testing.T) {
			raw, err := responseSchema(contract)
			require.NoError(t, err)
			var document any
			require.NoError(t, json.Unmarshal(raw, &document))
			object := document.(map[string]any)
			require.NotContains(t, object, "anyOf", "root unions are not supported by strict structured output")
			properties := object["properties"].(map[string]any)
			required := object["required"].([]any)
			require.Len(t, required, len(properties), "strict structured output requires every property")
			for name := range properties {
				require.Contains(t, required, name)
			}
			compiler := jsonschema.NewCompiler()
			require.NoError(t, compiler.AddResource("https://schemas.example/agent.json", document))
			schema, err := compiler.Compile("https://schemas.example/agent.json")
			require.NoError(t, err)
			failure := map[string]any{"code": "blocked", "summary": "Need assistance"}
			switch contract {
			case "implementation":
				failure["commit_title"] = ""
			case "review":
				failure["commit_title"] = ""
				failure["feedback"] = ""
				failure["approved"] = nil
			case "report":
				failure["report"] = ""
			}
			for _, code := range []string{"blocked", "failed"} {
				failure["code"] = code
				require.NoError(t, schema.Validate(failure))
			}
			for field, value := range map[string]any{"code": "unknown", "summary": "", "extra": true} {
				invalid := maps.Clone(failure)
				invalid[field] = value
				require.Error(t, schema.Validate(invalid), "%s=%v", field, value)
			}
			for _, field := range []string{"summary", "code"} {
				invalid := maps.Clone(failure)
				delete(invalid, field)
				require.Error(t, schema.Validate(invalid), "missing %s", field)
			}
			success := map[string]any{"summary": "Done", "code": "completed"}
			switch contract {
			case "implementation":
				success["commit_title"] = "fix: task"
			case "review":
				success["code"] = "approved"
				success["approved"] = true
				success["feedback"] = ""
				success["commit_title"] = "fix: task"
			case "report":
				success["report"] = "Findings"
			}
			require.NoError(t, schema.Validate(success))
		})
	}
}
