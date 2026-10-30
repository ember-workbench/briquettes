package githubpr

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

func TestTypedInputContract(t *testing.T) {
	fields := map[string]json.RawMessage{"candidate": json.RawMessage(`{"repository":"https://github.com/a/b.git","base_commit":"000000000000000000000000000000000000000a","commit":"000000000000000000000000000000000000000b","working_branch":"factory/job"}`)}
	fields["base_branch"] = json.RawMessage(`"main"`)
	fields["title"] = json.RawMessage(`"task"`)
	fields["body"] = json.RawMessage(`"summary"`)
	input, err := Descriptor().DecodeInput(steps.Invocation{}, fields)
	require.NoError(t, err)
	require.IsType(t, Input{}, input)
	d := Descriptor()
	result, err := d.DecodeResult(json.RawMessage(`{"outcome":"completed","url":"https://github.com/a/b/pull/1"}`))
	require.NoError(t, err)
	require.Equal(t, `"https://github.com/a/b/pull/1"`, string(result.Exports["url"]))
	for _, raw := range []string{`{"outcome":"completed"}`, `{"outcome":"completed","url":"x","extra":"x"}`} {
		_, err := d.DecodeResult(json.RawMessage(raw))
		require.Error(t, err)
	}
}
