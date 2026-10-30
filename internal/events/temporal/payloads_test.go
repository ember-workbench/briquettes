package temporal

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/converter"
)

func TestActivityPayloadsRemainOpaque(t *testing.T) {
	transform := NewTransformer(nil, nil, nil)
	raw := json.RawMessage(`{"execution_id":"job","step_id":"measure","visit":1,"worker_id":"worker","sample":{"value":9007199254740993}}`)
	payloads, err := converter.GetDefaultDataConverter().ToPayloads(raw)
	require.NoError(t, err)
	for range 1 {
		body, inv, err := transform.activityInput(payloads)
		require.NoError(t, err)
		require.JSONEq(t, string(raw), string(body))
		require.Equal(t, "measure", inv.StepID)
		result, err := transform.activityResult(payloads)
		require.NoError(t, err)
		require.JSONEq(t, string(raw), string(result))
	}
}
