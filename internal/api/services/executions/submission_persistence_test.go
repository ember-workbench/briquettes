package executions

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/client"

	temporaladapter "github.com/ember-workbench/briquettes/internal/api/adapters/temporal"
	"github.com/ember-workbench/briquettes/internal/events"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/plans"
)

type submissionMemory struct {
	mu        sync.Mutex
	items     map[string]executionmodel.SavedExecution
	saveError error
}

func (m *submissionMemory) Submission(_ context.Context, id string) (executionmodel.SavedExecution, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.items[id]
	if !ok {
		return v, events.ErrNotFound
	}
	return v, nil
}
func (m *submissionMemory) SavePlanAndExecution(_ context.Context, p plans.Plan, e executionmodel.Snapshot, timeout time.Duration) (executionmodel.SavedExecution, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.saveError != nil {
		return executionmodel.SavedExecution{}, m.saveError
	}
	if m.items == nil {
		m.items = map[string]executionmodel.SavedExecution{}
	}
	if v, ok := m.items[e.ExecutionID]; ok {
		return v, nil
	}
	v := executionmodel.SavedExecution{Plan: p, Snapshot: e, Timeout: timeout}
	data, _ := json.Marshal(v)
	_ = json.Unmarshal(data, &v)
	m.items[e.ExecutionID] = v
	return v, nil
}
func (m *submissionMemory) ConfirmStart(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := m.items[id]
	v.Confirmed = true
	m.items[id] = v
	return nil
}

func TestSubmitDoesNotStartAfterSaveFailure(t *testing.T) {
	service, engine := configuredExecutions(t)
	service.Repository = &submissionMemory{saveError: errors.New("database unavailable")}
	_, err := service.Submit(context.Background(), Request{ID: "run-1", RepositoryID: "project", Workflow: "report-fixture", Inputs: map[string]string{"task_title": "original"}})
	require.Error(t, err)
	require.Empty(t, engine.executions)
}

type lostStartReply struct {
	*captureTemporal
	lose bool
}

func (c *lostStartReply) ExecuteWorkflow(ctx context.Context, options client.StartWorkflowOptions, name any, args ...any) (client.WorkflowRun, error) {
	run, err := c.captureTemporal.ExecuteWorkflow(ctx, options, name, args...)
	if c.lose {
		c.lose = false
		return nil, errors.New("reply lost")
	}
	return run, err
}

func TestSubmitRetryUsesSavedSnapshot(t *testing.T) {
	service, engine := configuredExecutions(t)
	service.Engine = temporaladapter.New(&lostStartReply{captureTemporal: engine, lose: true}, "namespace")
	request := Request{ID: "run-1", RepositoryID: "project", Workflow: "report-fixture", Inputs: map[string]string{"task_title": "original"}}
	_, err := service.Submit(context.Background(), request)
	require.Error(t, err)
	var savedError *SubmissionError
	require.ErrorAs(t, err, &savedError)
	require.Equal(t, "run-1", savedError.Submission.ExecutionID)
	require.NotEmpty(t, savedError.Submission.PlanID)
	service.Catalog = nil
	request.Inputs["task_title"] = "changed"
	result, err := service.Submit(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, savedError.Submission, result)
	require.Len(t, engine.executions, 1)
	require.Equal(t, "original", engine.executions["run-1"].Inputs["task_title"])
}

func TestReusedEngineIDCannotAttachAnotherPlan(t *testing.T) {
	service, engine := configuredExecutions(t)
	request := Request{ID: "run-1", RepositoryID: "project", Workflow: "report-fixture", Inputs: map[string]string{"task_title": "original"}}
	_, err := service.Submit(context.Background(), request)
	require.NoError(t, err)
	service.Repository = &submissionMemory{} // Application-data reset leaves the engine execution intact.
	_, err = service.Submit(context.Background(), request)
	require.Error(t, err, "a new plan must not inherit an old execution with the same run ID")
	require.Len(t, engine.executions, 1)
	saved, err := service.Repository.Submission(context.Background(), "run-1")
	require.NoError(t, err)
	service.Queries = recordedRunStub{run: executionmodel.Execution{ID: "run-1", PlanID: saved.Plan.ID}}
	observed, err := service.Status(context.Background(), "run-1")
	require.NoError(t, err)
	require.Equal(t, "failed", observed.State)
	require.Nil(t, observed.ExecutionResult, "do not expose the old execution's results")
	require.ErrorIs(t, service.Cancel(context.Background(), "run-1"), ErrExecutionConflict)
}

type recordedRunStub struct {
	events.QueryRepository
	run executionmodel.Execution
}

func (s recordedRunStub) Execution(context.Context, string) (executionmodel.Execution, error) {
	return s.run, nil
}
