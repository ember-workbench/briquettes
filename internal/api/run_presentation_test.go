package api

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/stretchr/testify/require"
)

func TestRunPresentation(t *testing.T) {
	snapshot, _ := json.Marshal(definition.Execution{Definition: definition.Definition{Steps: []definition.Step{{ID: "implement", Operation: "agent.run"}, {ID: "checks", Operation: "github.ci.inspect"}}}})
	for _, tc := range []struct {
		state  string
		result json.RawMessage
		want   string
	}{
		{"running", nil, "running"},
		{"failed", nil, "failed"},
		{"completed", json.RawMessage(`{"outcome":"completed","exports":{}}`), "completed"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			value := history.RunHistory{Run: history.Run{State: tc.state, AcceptedSnapshot: snapshot}, Executions: []history.Execution{{ID: "e", State: tc.state}}, Visits: []history.Visit{{ExecutionID: "e", StepID: "implement", Visit: 1, WorkerID: "coder", Result: tc.result}}, Sessions: []history.Session{{ID: "s", Correlation: history.Correlation{ExecutionID: "e", StepID: "implement", Visit: 1, WorkerID: "coder"}, State: "running"}}}
			presentRunHistory(&value)
			require.Equal(t, "agent.run", value.Visits[0].Operation)
			require.Equal(t, tc.want, value.Visits[0].State)
		})
	}
	value := history.RunHistory{Run: history.Run{State: "completed", AcceptedSnapshot: snapshot}, Visits: []history.Visit{{StepID: "checks", Visit: 1, Result: json.RawMessage(`{"outcome":"failed","exports":{}}`)}}}
	presentRunHistory(&value)
	require.Equal(t, "failed", value.Visits[0].State, "successful inspection is not passing CI")
}

func TestPendingOperationsExposeWorkflowIdentity(t *testing.T) {
	raw, _ := json.Marshal(definition.Execution{Definition: definition.Definition{Steps: []definition.Step{{ID: "implement", Operation: "agent.run"}}}})
	items := []history.ActivitySnapshot{{ActivityID: "implement/2/agent", ActivityType: "ImplementV1", State: "Started", Attempt: 2, ObservedAt: time.Now().UTC()}}
	result := pendingOperations(raw, &items)
	require.NotNil(t, result)
	require.Len(t, *result, 1)
	require.Equal(t, "implement", (*result)[0].StepId)
	require.Equal(t, int64(2), (*result)[0].Visit)
	require.Equal(t, "agent.run", (*result)[0].Operation)
	require.Equal(t, "running", string((*result)[0].State))
	encoded, err := json.Marshal(result)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "activity")
	require.NotContains(t, string(encoded), "ImplementV1")
}
