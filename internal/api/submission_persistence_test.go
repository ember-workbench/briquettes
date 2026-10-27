package api

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/a2aproject/a2a-go/a2a"
	"sync"
	"testing"
	"time"

	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/client"
)

type submissionMemory struct {
	mu        sync.Mutex
	items     map[string]definition.SavedRun
	saveError error
}

func (m *submissionMemory) Submission(_ context.Context, id string) (definition.SavedRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.items[id]
	if !ok {
		return v, history.ErrNotFound
	}
	return v, nil
}
func (m *submissionMemory) SavePlanAndRun(_ context.Context, p execution.Plan, e definition.Execution, timeout time.Duration) (definition.SavedRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.saveError != nil {
		return definition.SavedRun{}, m.saveError
	}
	if m.items == nil {
		m.items = map[string]definition.SavedRun{}
	}
	if v, ok := m.items[e.RunID]; ok {
		return v, nil
	}
	v := definition.SavedRun{Plan: p, Snapshot: e, Timeout: timeout}
	data, _ := json.Marshal(v)
	_ = json.Unmarshal(data, &v)
	m.items[e.RunID] = v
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
	service, engine := configuredRuns(t)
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
	service, engine := configuredRuns(t)
	service.Client = &lostStartReply{captureTemporal: engine, lose: true}
	request := Request{ID: "run-1", RepositoryID: "project", Workflow: "report-fixture", Inputs: map[string]string{"task_title": "original"}}
	_, err := service.Submit(context.Background(), request)
	require.Error(t, err)
	var savedError *SubmissionError
	require.ErrorAs(t, err, &savedError)
	require.Equal(t, "run-1", savedError.Submission.RunID)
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
	service, engine := configuredRuns(t)
	request := Request{ID: "run-1", RepositoryID: "project", Workflow: "report-fixture", Inputs: map[string]string{"task_title": "original"}}
	_, err := service.Submit(context.Background(), request)
	require.NoError(t, err)
	service.Repository = &submissionMemory{} // Application-data reset leaves the engine execution intact.
	_, err = service.Submit(context.Background(), request)
	require.Error(t, err, "a new plan must not inherit an old execution with the same run ID")
	require.Len(t, engine.executions, 1)
	saved, err := service.Repository.Submission(context.Background(), "run-1")
	require.NoError(t, err)
	service.Queries = history.NewQueries(recordedRunStub{run: history.Run{ID: "run-1", PlanID: saved.Plan.ID}})
	observed, err := service.Status(context.Background(), "run-1")
	require.NoError(t, err)
	require.Equal(t, "failed", observed.State)
	require.Nil(t, observed.ExecutionResult, "do not expose the old execution's results")
	require.ErrorIs(t, service.Cancel(context.Background(), "run-1"), ErrRunConflict)
}

type recordedRunStub struct {
	history.QueryRepository
	run history.Run
}

func (s recordedRunStub) Run(context.Context, string) (history.Run, error) { return s.run, nil }

func TestSavedSubmissionErrorRetainsA2AIdentity(t *testing.T) {
	err := a2aError(&SubmissionError{Submission: Submission{RunID: "run", PlanID: "plan", StatusURL: "/api/runs/run"}, Cause: errors.New("reply lost")})
	var protocolError *a2a.Error
	require.ErrorAs(t, err, &protocolError)
	require.Equal(t, "run", protocolError.Details["run_id"])
	require.Equal(t, "plan", protocolError.Details["plan_id"])
}

func TestHistoryUsesFullRunSummary(t *testing.T) {
	run := history.Run{ID: "run", PlanID: "plan", State: "completed", ExecutionResult: &execution.Result{Outcome: "changes_requested"}}
	response := toWireHistory(history.RunHistory{Run: run})
	require.NotNil(t, response.Run.ExecutionResult)
	require.Equal(t, "changes_requested", response.Run.ExecutionResult.Outcome)
}
