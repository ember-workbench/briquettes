package executions

import (
	"context"
	"encoding/json"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestJobRootContainsOnlyIdentityWorkflowAndInputs(t *testing.T) {
	data, err := json.Marshal(Request{RepositoryID: "project", ID: "job", Workflow: "software-change", Inputs: map[string]string{"repository": "https://github.com/a/b.git", "base_branch": "main", "working_branch": "feature"}})
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields) != 4 {
		t.Fatalf("unexpected request root fields: %s", data)
	}
	for _, key := range []string{"repository", "execution_id", "workflow", "inputs"} {
		if _, ok := fields[key]; !ok {
			t.Fatal("missing root field", key)
		}
	}
}

func TestExecutionErrorsUseApplicationTerminology(t *testing.T) {
	require.EqualError(t, ErrInvalidExecution, "invalid execution")
	require.EqualError(t, ErrExecutionNotFound, "execution not found")
	service := &Service{}
	_, err := service.Status(context.Background(), "invalid/id")
	require.EqualError(t, err, "invalid execution: invalid execution ID")
	require.EqualError(t, service.Cancel(context.Background(), "invalid/id"), "invalid execution: invalid execution ID")
}
