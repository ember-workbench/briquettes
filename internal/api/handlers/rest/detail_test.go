package rest

import (
	"testing"

	"github.com/stretchr/testify/require"

	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

func TestHistoryUsesFullRunSummary(t *testing.T) {
	run := executionmodel.Execution{
		ID: "run", PlanID: "plan", State: "completed",
		ExecutionResult: &executionmodel.Result{Outcome: "changes_requested"},
	}
	response := toWireDetail(executionapp.State{Execution: run})
	require.NotNil(t, response.Execution.ExecutionResult)
	require.Equal(t, "changes_requested", response.Execution.ExecutionResult.Outcome)
}
