package executions

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
)

func TestRunPresentation(t *testing.T) {
	snapshot, _ := json.Marshal(executionmodel.Snapshot{Definition: definition.Definition{Steps: []definition.Step{{ID: "implement", Operation: "agent.run"}, {ID: "checks", Operation: "github.ci.inspect"}}}})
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
			value := Detail{Execution: executionmodel.Execution{State: tc.state, AcceptedSnapshot: snapshot}, TemporalExecutions: []events.TemporalExecution{{ID: "e", State: tc.state}}, Visits: []executionmodel.Visit{{TemporalExecutionID: "e", StepID: "implement", Visit: 1, WorkerID: "coder", Result: tc.result}}, Sessions: []events.Session{{ID: "s", TemporalExecutionID: "e", StepID: "implement", Visit: 1, WorkerID: "coder", State: "running"}}}
			presentDetail(&value, testRegistry(t))
			require.Equal(t, "agent.run", value.Visits[0].Operation)
			require.Equal(t, tc.want, value.Visits[0].State)
		})
	}
	value := Detail{Execution: executionmodel.Execution{State: "completed", AcceptedSnapshot: snapshot}, Visits: []executionmodel.Visit{{StepID: "checks", Visit: 1, Result: json.RawMessage(`{"outcome":"failed","exports":{}}`)}}}
	presentDetail(&value, testRegistry(t))
	require.Equal(t, "failed", value.Visits[0].State, "successful inspection is not passing CI")
}

func TestAcceptedReviewIsNotCompletedDuringPublication(t *testing.T) {
	for _, phase := range []string{"commit", "push"} {
		t.Run(phase, func(t *testing.T) {
			snapshot, err := json.Marshal(executionmodel.Snapshot{Definition: definition.Definition{Steps: []definition.Step{{ID: "review", Worker: "reviewer", Operation: "agent.run", With: map[string]stepcontract.Binding{"result_contract": {Value: json.RawMessage(`"review"`)}}}}}})
			require.NoError(t, err)
			value := Detail{Execution: executionmodel.Execution{State: "running", AcceptedSnapshot: snapshot}, TemporalExecutions: []events.TemporalExecution{{ID: "temporal", State: "running"}}, Visits: []executionmodel.Visit{{TemporalExecutionID: "temporal", StepID: "review", Visit: 1, WorkerID: "reviewer", Result: json.RawMessage(`{"outcome":"approved","summary":"accepted","feedback":"","commit_title":"fix: review"}`)}}, Sessions: []events.Session{{TemporalExecutionID: "temporal", StepID: "review", Visit: 1, WorkerID: "reviewer", State: "accepted"}}, Attempts: []executionmodel.Attempt{{TemporalExecutionID: "temporal", StepID: "review", Visit: 1, WorkerID: "reviewer", ActivityID: "review/1/" + phase, ActivityType: map[string]string{"commit": "CommitWorkspaceV1", "push": "PushCandidateV1"}[phase], State: "running"}}}
			presentDetail(&value, testRegistry(t))
			require.Equal(t, "running", value.Visits[0].State)
		})
	}
}
func TestPublicationFailureDoesNotShowCompletedVisit(t *testing.T) {
	snapshot, err := json.Marshal(executionmodel.Snapshot{Definition: definition.Definition{Steps: []definition.Step{{ID: "review", Worker: "reviewer", Operation: "agent.run", With: map[string]stepcontract.Binding{"result_contract": {Value: json.RawMessage(`"review"`)}}}}}})
	require.NoError(t, err)
	value := Detail{Execution: executionmodel.Execution{State: "running", AcceptedSnapshot: snapshot}, TemporalExecutions: []events.TemporalExecution{{ID: "temporal", State: "running"}}, Visits: []executionmodel.Visit{{TemporalExecutionID: "temporal", StepID: "review", Visit: 1, WorkerID: "reviewer", Result: json.RawMessage(`{"outcome":"approved","summary":"accepted","feedback":"","commit_title":"fix: review"}`)}}, Sessions: []events.Session{{TemporalExecutionID: "temporal", StepID: "review", Visit: 1, WorkerID: "reviewer", State: "accepted"}}, Attempts: []executionmodel.Attempt{{TemporalExecutionID: "temporal", StepID: "review", Visit: 1, WorkerID: "reviewer", ActivityType: "PushCandidateV1", State: "failed"}}}
	presentDetail(&value, testRegistry(t))
	require.Equal(t, "failed", value.Visits[0].State)
}

func TestRegisteredPhaseCompletionAndConfiguredPolling(t *testing.T) {
	descriptor := stepcontract.Descriptor{Operation: "fixture.measure", Contract: stepcontract.Contract{Outcomes: []string{"sampling", "ready"}}, Phases: []stepcontract.Phase{{Activity: "MeasureV1", Name: "sampling", Completion: func(_ json.RawMessage, raw json.RawMessage) (stepcontract.Completion, error) {
		var result struct {
			Outcome string `json:"outcome"`
			Reading int    `json:"reading"`
		}
		if err := stepcontract.Decode(raw, &result); err != nil {
			return stepcontract.Completion{}, err
		}
		if result.Reading != 42 {
			return stepcontract.Completion{}, fmt.Errorf("invalid measurement")
		}
		return stepcontract.Completion{State: stepcontract.CompletionCompleted, Outcome: result.Outcome}, nil
	}}}}
	registry, err := stepcontract.NewRegistry(descriptor)
	require.NoError(t, err)
	snapshot, err := json.Marshal(executionmodel.Snapshot{Definition: definition.Definition{Steps: []definition.Step{{ID: "measure", Worker: "measurement-worker", Operation: "fixture.measure", Poll: &definition.PollPolicy{Outcome: "sampling"}}}}})
	require.NoError(t, err)
	for _, tc := range []struct {
		outcome string
		reading int
		want    string
	}{{"sampling", 42, "running"}, {"ready", 42, "completed"}, {"ready", 0, "running"}} {
		t.Run(fmt.Sprintf("%s-%d", tc.outcome, tc.reading), func(t *testing.T) {
			facts, err := json.Marshal(map[string]any{"input": map[string]any{"sample": 42}, "result": map[string]any{"outcome": tc.outcome, "reading": tc.reading}})
			require.NoError(t, err)
			value := Detail{Execution: executionmodel.Execution{State: "running", AcceptedSnapshot: snapshot}, TemporalExecutions: []events.TemporalExecution{{ID: "temporal", State: "running"}}, Visits: []executionmodel.Visit{{TemporalExecutionID: "temporal", StepID: "measure", Visit: 1, WorkerID: "measurement-worker"}}, Attempts: []executionmodel.Attempt{{TemporalExecutionID: "temporal", StepID: "measure", Visit: 1, WorkerID: "measurement-worker", ActivityID: "measure/1/1", ActivityType: "MeasureV1", State: "completed", Details: facts}}}
			presentDetail(&value, registry)
			require.Equal(t, tc.want, value.Visits[0].State)
			require.Equal(t, "sampling", value.Attempts[0].Phase)
		})
	}
}
