package agent

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
)

func TestResponseSchemasAllowOnlyNormalOutcomes(t *testing.T) {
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
			success := map[string]any{"summary": "Done", "code": "completed"}
			switch contract {
			case "implementation":
				success["commit_title"] = "fix: task"
			case "review":
				success["code"] = "approved"
				success["feedback"] = ""
				success["commit_title"] = "fix: task"
			case "report":
				success["report"] = "Findings"
			}
			require.NoError(t, schema.Validate(success))
			for _, code := range []string{"blocked", "failed", "unknown"} {
				invalid := maps.Clone(success)
				invalid["code"] = code
				require.Error(t, schema.Validate(invalid), "code=%s", code)
			}
			if contract == "review" {
				success["code"] = "changes_requested"
				success["feedback"] = "Fix the handler"
				require.NoError(t, schema.Validate(success))
				for _, approved := range []any{true, false, nil} {
					invalid := maps.Clone(success)
					invalid["approved"] = approved
					require.Error(t, schema.Validate(invalid), "removed approved field")
				}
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
		})
	}
}
