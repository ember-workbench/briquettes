package orchestrator

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
)

func TestSessionSharedAcrossDirectories(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetWorkerOptions(worker.Options{EnableSessionWorker: true})
	env.ExecuteWorkflow(func(ctx workflow.Context) ([]string, error) {
		run, cancel := workflow.WithCancel(ctx)
		defer cancel()
		sessions := newWorkerSessions(run, cancel)
		defer sessions.Complete()
		ids := []string{}
		for _, workerID := range []string{"development", "development", "security"} {
			call, err := sessions.Context(definition.WorkerDescriptor{ID: workerID, Queue: workerID}, time.Minute)
			if err != nil {
				return nil, err
			}
			ids = append(ids, workflow.GetSessionInfo(call).SessionID)
		}
		require.Nil(t, workflow.GetSessionInfo(run), "ordinary dispatch keeps the base context")
		return ids, nil
	})
	require.NoError(t, env.GetWorkflowError())
	var ids []string
	require.NoError(t, env.GetWorkflowResult(&ids))
	require.NotEmpty(t, ids[0])
	require.Equal(t, ids[0], ids[1], "directory selection cannot change worker affinity")
	require.NotEqual(t, ids[0], ids[2])
}

func TestSessionCompletionReleasesAllWorkers(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetWorkerOptions(worker.Options{EnableSessionWorker: true})
	env.ExecuteWorkflow(func(ctx workflow.Context) error {
		run, cancel := workflow.WithCancel(ctx)
		defer cancel()
		sessions := newWorkerSessions(run, cancel)
		contexts := []workflow.Context{}
		for _, id := range []string{"development", "security"} {
			call, err := sessions.Context(definition.WorkerDescriptor{ID: id, Queue: id}, time.Minute)
			if err != nil {
				return err
			}
			contexts = append(contexts, call)
		}
		sessions.Complete()
		for _, call := range contexts {
			require.Equal(t, workflow.SessionStateClosed, workflow.GetSessionInfo(call).SessionState)
		}
		return nil
	})
	require.NoError(t, env.GetWorkflowError())
}
