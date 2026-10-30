package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"

	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
)

func TestActivityLogsInheritInvocationAndAttempt(t *testing.T) {
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(logging.NewHandler(slog.NewJSONHandler(&output, nil))))
	t.Cleanup(func() { slog.SetDefault(previous) })
	fn := guard(definition.WorkerDescriptor{ID: "github", Revision: "1"}, nil, func(ctx context.Context, input testInput) (string, error) {
		slog.InfoContext(ctx, "inspecting candidate")
		return "passed", nil
	})
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestActivityEnvironment()
	env.RegisterActivity(fn)
	_, err := env.ExecuteActivity(fn, testInput{ExecutionID: "job-1", StepID: "checks", Visit: 2, WorkerID: "github", WorkerRevision: "1", WorkflowDigest: "snapshot"})
	require.NoError(t, err)
	decoder := json.NewDecoder(&output)
	for range 3 {
		var record map[string]any
		require.NoError(t, decoder.Decode(&record))
		require.Equal(t, "job-1", record["execution_id"])
		require.Equal(t, "checks", record["step_id"])
		require.Equal(t, float64(2), record["visit"])
		require.Equal(t, "github", record["worker_id"])
		require.Equal(t, "1", record["worker_revision"])
		require.Equal(t, "snapshot", record["workflow_digest"])
		require.Equal(t, float64(1), record["attempt"])
		require.NotEmpty(t, record["temporal_run_id"])
		require.NotEmpty(t, record["activity_id"])
		require.NotEmpty(t, record["temporal_execution_id"])
		require.NotEmpty(t, record["attempt_id"])
	}
}
