package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

type restExecutions struct {
	input  executionapp.Request
	status executionmodel.Execution
	err    error
}

func (j *restExecutions) Submit(_ context.Context, input executionapp.Request) (executionapp.Submission, error) {
	j.input = input
	return executionapp.Submission{ExecutionID: "job"}, j.err
}
func (j *restExecutions) Status(context.Context, string) (executionmodel.Execution, error) {
	return j.status, j.err
}
func (j *restExecutions) Cancel(context.Context, string) error { return j.err }
func (j *restExecutions) Health(context.Context) error         { return j.err }

func TestGeneratedRESTAdapterRoundTrip(t *testing.T) {
	executions := &restExecutions{status: executionmodel.Execution{ID: "job", State: "completed", ExecutionResult: &executionmodel.Result{
		Outcome: "reported", Visits: []stepcontract.VisitResult{{Invocation: stepcontract.Invocation{ExecutionID: "job", StepID: "investigate", Visit: 1},
			Result: stepcontract.Result{Outcome: "reported", Exports: map[string]json.RawMessage{"report": json.RawMessage(`{"number":9007199254740993}`)}}}},
	}}}
	server := httptest.NewServer(authenticatedTestHandler(executions, Config{}))
	defer server.Close()
	client, err := wire.NewClientWithResponses(server.URL)
	require.NoError(t, err)
	submission, err := client.SubmitExecutionWithResponse(context.Background(), wire.ExecutionRequest{Repository: "project", Workflow: "triage", Inputs: map[string]string{"task_title": ""}})
	require.NoError(t, err)
	require.Equal(t, 202, submission.StatusCode())
	require.Equal(t, "job", submission.JSON202.ExecutionId)
	require.Equal(t, "/api/executions/job", submission.JSON202.StatusUrl)
	require.Equal(t, map[string]string{"task_title": ""}, executions.input.Inputs)
	status, err := client.GetExecutionWithResponse(context.Background(), "job")
	require.NoError(t, err)
	require.Equal(t, 200, status.StatusCode())
	require.Contains(t, string(status.Body), "9007199254740993")
	require.Equal(t, "reported", status.JSON200.ExecutionResult.Outcome)
	result, err := client.CancelExecutionWithResponse(context.Background(), "job")
	require.NoError(t, err)
	require.Equal(t, 202, result.StatusCode())
	require.True(t, result.JSON202.CancelRequested)
}
