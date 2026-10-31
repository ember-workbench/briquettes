package definition

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStepTypeConfiguration(t *testing.T) {
	configured := strings.ReplaceAll(workspaceWorkflow, "operation:", "type:")
	d, err := Parse([]byte(configured))
	require.NoError(t, err)
	encoded, err := json.Marshal(d.Steps[0])
	require.NoError(t, err)
	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(encoded, &fields))
	require.JSONEq(t, `"agent.implement"`, string(fields["type"]))
	require.NotContains(t, fields, "operation")
	_, err = Parse([]byte(strings.ReplaceAll(configured, "type:", "operation:")))
	require.ErrorContains(t, err, `unknown field "operation"`)
}
