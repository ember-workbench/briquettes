package workspacemanager

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
	"github.com/ember-workbench/briquettes/pkg/rsync"
)

func TestManagerRejectsUnsafeWorkspaceReferencesBeforeTransfer(t *testing.T) {
	manager, err := New(Config{Root: t.TempDir(), Transfer: rsync.Client{KeyFile: "/keys/client", KnownHosts: "/keys/known_hosts"}})
	require.NoError(t, err)
	for _, input := range []workspaceflow.SetupInput{
		{Invocation: steps.Invocation{ExecutionID: "../escape", WorkerID: "development"}, Group: "development"},
		{Invocation: steps.Invocation{ExecutionID: "job", WorkerID: "development"}, Group: "../escape"},
		{Invocation: steps.Invocation{ExecutionID: "job", WorkerID: "development"}, Group: "development", Names: []string{"../escape"}},
		{Invocation: steps.Invocation{ExecutionID: "job", WorkerID: "development"}, Group: "development", Source: &workspaceflow.CopyRef{ExecutionID: "other", Group: "development", RunID: "run", StepID: "step", Visit: 1}},
	} {
		_, err := manager.Setup(context.Background(), input)
		require.Error(t, err)
		var failure *temporal.ApplicationError
		require.ErrorAs(t, err, &failure)
		require.True(t, failure.NonRetryable())
		require.Equal(t, "InvalidExecutionWorkspace", failure.Type())
	}
	_, err = manager.Save(context.Background(), workspaceflow.SaveInput{Invocation: steps.Invocation{ExecutionID: "job", WorkerID: "development"}, Group: "development", RunID: "../escape"})
	require.Error(t, err)
	err = manager.Cleanup(context.Background(), workspaceflow.CleanupInput{Target: workspaceflow.Target{Endpoint: "unconfigured"}, Saved: workspaceflow.CopyRef{ExecutionID: "job", Group: "development", RunID: "run", StepID: "step", Visit: 1}})
	require.Error(t, err)
}
