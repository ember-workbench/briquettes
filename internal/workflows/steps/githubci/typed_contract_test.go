package githubci

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

func TestTypedInputContract(t *testing.T) {
	fields := map[string]json.RawMessage{"candidate": json.RawMessage(`{"repository":"https://github.com/a/b.git","base_commit":"000000000000000000000000000000000000000a","commit":"000000000000000000000000000000000000000b","working_branch":"factory/job"}`)}

	input, err := Descriptor().DecodeInput(steps.Invocation{}, fields)
	require.NoError(t, err)
	require.IsType(t, Input{}, input)
	for key, value := range map[string]any{"workflow": "ci.yml", "event": "push", "required_jobs": []string{"test"}} {
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		fields[key] = raw
		_, err = Descriptor().DecodeInput(steps.Invocation{}, fields)
		require.Error(t, err)
		delete(fields, key)
	}
}

func TestCIChecksRejectRemovedReportFields(t *testing.T) {
	for _, field := range []string{"workflow", "execution_id", "run_attempt", "run_url", "jobs"} {
		raw, err := json.Marshal(map[string]any{field: nil})
		require.NoError(t, err)
		require.Error(t, Descriptor().Contract.Outputs["checks"].Validate(raw))
	}
}

func TestCheckReportContractRejectsInvalidEvidence(t *testing.T) {
	for _, raw := range []string{
		`{}`,
		`{"status":"unknown","candidate_commit":"000000000000000000000000000000000000000a","feedback":""}`,
		`{"status":"passed","candidate_commit":"branch","feedback":""}`,
		`{"status":"passed","candidate_commit":"000000000000000000000000000000000000000a","feedback":"","log_artifact":{}}`,
	} {
		require.Error(t, Descriptor().Contract.Outputs["checks"].Validate(json.RawMessage(raw)), raw)
	}
}
