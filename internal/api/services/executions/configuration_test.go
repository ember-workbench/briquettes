package executions

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestConfiguredDuplicatePreservesFirstSubmission(t *testing.T) {
	executions, capture := configuredExecutions(t)
	job := configuredJob("job", "software-change", configuredInputs())
	if _, err := executions.Submit(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	first, err := json.Marshal(capture.executions["job"])
	require.NoError(t, err)
	job.Inputs["task_title"] = "different"
	if _, err := executions.Submit(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	after, err := json.Marshal(capture.executions["job"])
	require.NoError(t, err)
	require.JSONEq(t, string(first), string(after), "duplicate changed the first accepted snapshot")
	require.Equal(t, "configuration", capture.executions["job"].Source.Kind)
	require.Equal(t, "factory-v1-development", capture.executions["job"].Workers["development"].Queue)
	if capture.executions["job"].Inputs["task_title"] != "fix" {
		t.Fatal("duplicate replaced original")
	}
}

func TestGenericWorkflowDoesNotManufactureTask(t *testing.T) {
	executions, capture := configuredExecutions(t)
	_, err := executions.Submit(context.Background(), configuredJob("report-job", "custom-report", map[string]string{"issue_url": "https://trollee.example/issues/123"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := capture.executions["report-job"].Inputs["task_title"]; ok {
		t.Fatal("injected undeclared task")
	}
}

func TestConfiguredStatus(t *testing.T) {
	executions, _ := configuredExecutions(t)
	status, err := executions.Status(context.Background(), "job")
	if err != nil || status.ExecutionResult == nil || status.ExecutionResult.Outcome != "reported" {
		t.Fatal(status, err)
	}
}

func TestJobOuterDeadlineIsDeploymentOwned(t *testing.T) {
	executions, capture := configuredExecutions(t)
	executions.ExecutionTimeout = 72 * time.Hour
	if _, err := executions.Submit(context.Background(), configuredJob("long", "software-change", configuredInputs())); err != nil {
		t.Fatal(err)
	}
	if capture.options.WorkflowExecutionTimeout != 72*time.Hour {
		t.Fatal(capture.options.WorkflowExecutionTimeout)
	}
}

func TestConfiguredSubmissionDoesNotInventDemoTask(t *testing.T) {
	executions, _ := configuredExecutions(t)
	if _, err := executions.Submit(context.Background(), configuredJob("missing-task", "report-fixture", nil)); err == nil {
		t.Fatal("invented task")
	}

}

func TestSubmissionRejectsUnknownRepositoryOrWorkflow(t *testing.T) {
	executions, capture := configuredExecutions(t)
	for _, job := range []Request{
		{ID: "invalid"},
		{ID: "invalid", RepositoryID: "missing", Workflow: "software-change", Inputs: configuredInputs()},
		{ID: "invalid", RepositoryID: "project", Workflow: "missing", Inputs: configuredInputs()},
	} {
		_, err := executions.Submit(context.Background(), job)
		require.ErrorIs(t, err, ErrInvalidExecution)
	}
	require.Empty(t, capture.executions)
}
