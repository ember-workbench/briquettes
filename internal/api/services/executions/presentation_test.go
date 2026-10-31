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

func presentationSnapshot(t *testing.T, configuredSteps ...definition.Step) json.RawMessage {
	t.Helper()
	snapshot := executionmodel.Snapshot{
		Definition: definition.Definition{Steps: configuredSteps},
	}
	raw, err := json.Marshal(snapshot)
	require.NoError(t, err)
	return raw
}

func TestVisitPresentationMatchesExecutionState(t *testing.T) {
	snapshot := presentationSnapshot(t, definition.Step{ID: "implement", Type: "agent.implement"})
	cases := []struct {
		name   string
		state  string
		result json.RawMessage
		want   string
	}{
		{name: "active execution", state: "running", want: "running"},
		{name: "failed execution", state: "failed", want: "failed"},
		{
			name: "completed visit result", state: "completed", want: "completed",
			result: json.RawMessage(`{"outcome":"completed","exports":{}}`),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			value := Detail{
				Execution: executionmodel.Execution{
					State: tc.state, ObservationScope: "e", AcceptedSnapshot: snapshot,
				},
				TemporalExecutions: []events.TemporalExecution{{ID: "e", State: tc.state}},
				Visits: []executionmodel.Visit{
					{
						ID: "stored-visit", TemporalExecutionID: "e", StepID: "implement",
						Visit: 1, WorkerID: "coder", Result: tc.result,
					},
				},
				Sessions: []events.Session{
					{
						ID: "s", VisitID: "stored-visit", TemporalExecutionID: "e",
						StepID: "implement", Visit: 1, WorkerID: "coder", State: "running",
					},
				},
			}

			presentDetail(&value, testRegistry(t))

			require.Equal(t, "agent.implement", value.Visits[0].Operation)
			require.Equal(t, tc.want, value.Visits[0].State)
		})
	}
}

func TestCompletedInspectionPreservesFailedCIOutcome(t *testing.T) {
	value := Detail{
		Execution: executionmodel.Execution{
			State: "completed",
			AcceptedSnapshot: presentationSnapshot(t,
				definition.Step{ID: "checks", Type: "github.ci.inspect"},
			),
		},
		Visits: []executionmodel.Visit{
			{
				ID: "stored-visit", StepID: "checks", Visit: 1,
				Result: json.RawMessage(`{"outcome":"failed","exports":{}}`),
			},
		},
	}

	presentDetail(&value, testRegistry(t))

	require.Equal(t, "failed", value.Visits[0].State, "successful inspection is not passing CI")
}

func acceptedReviewDetail(t *testing.T) Detail {
	t.Helper()
	step := definition.Step{
		ID: "review", Worker: "reviewer", Type: "agent.review",
		With: map[string]stepcontract.Binding{},
	}
	return Detail{
		Execution: executionmodel.Execution{
			State: "running", ObservationScope: "temporal",
			AcceptedSnapshot: presentationSnapshot(t, step),
		},
		TemporalExecutions: []events.TemporalExecution{{ID: "temporal", State: "running"}},
		Visits: []executionmodel.Visit{
			{
				ID: "stored-visit", TemporalExecutionID: "temporal",
				StepID: "review", Visit: 1, WorkerID: "reviewer",
				Result: json.RawMessage(`{"outcome":"approved","summary":"accepted","feedback":"","commit_title":"fix: review"}`),
			},
		},
		Sessions: []events.Session{
			{
				VisitID: "stored-visit", TemporalExecutionID: "temporal",
				StepID: "review", Visit: 1, WorkerID: "reviewer", State: "accepted",
			},
		},
	}
}

func TestAcceptedReviewWaitsForItsOwnActivityCompletion(t *testing.T) {
	value := acceptedReviewDetail(t)
	value.Attempts = []executionmodel.Attempt{{
		VisitID: "stored-visit", TemporalExecutionID: "temporal",
		StepID: "review", Visit: 1, WorkerID: "reviewer",
		ActivityID: "review/1/activity", ActivityType: "ReviewV1", State: "running",
	}}
	presentDetail(&value, testRegistry(t))
	require.Equal(t, "running", value.Visits[0].State)
}

func TestCompletedReviewDoesNotWaitForSeparateGitStep(t *testing.T) {
	value := acceptedReviewDetail(t)
	value.Execution.AcceptedSnapshot = presentationSnapshot(t,
		definition.Step{ID: "review", Worker: "reviewer", Type: "agent.review"},
		definition.Step{ID: "publish", Worker: "reviewer", Type: "git.commit"},
	)
	value.Visits = append(value.Visits, executionmodel.Visit{
		ID: "commit-visit", TemporalExecutionID: "temporal", StepID: "publish", Visit: 1,
	})
	value.Attempts = []executionmodel.Attempt{
		{
			VisitID: "stored-visit", TemporalExecutionID: "temporal", StepID: "review",
			ActivityID: "review/1/activity", ActivityType: "ReviewV1", State: "completed",
			Details: json.RawMessage(`{"result":{"outcome":"approved","summary":"accepted","feedback":"","commit_title":"review: complete","workspace":{"execution_id":"job","group":"reviewer","name":"working"}}}`),
		},
		{
			VisitID: "commit-visit", TemporalExecutionID: "temporal", StepID: "publish",
			ActivityID: "publish/1/activity", ActivityType: "CommitWorkspaceV1", State: "running",
		},
	}
	presentDetail(&value, testRegistry(t))
	require.Equal(t, "completed", value.Visits[0].State)
	require.Empty(t, value.Attempts[0].Phase)
	require.Equal(t, "running", value.Visits[1].State)
}

func TestAttemptFailureWaitsForWorkflowOutcome(t *testing.T) {
	cases := []struct {
		name          string
		workflowState string
		want          string
	}{
		{name: "attempt failure while workflow runs", workflowState: "running", want: "running"},
		{name: "authoritative workflow failure", workflowState: "failed", want: "failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			value := acceptedReviewDetail(t)
			value.Execution.State = tc.workflowState
			value.Attempts = []executionmodel.Attempt{
				{
					VisitID: "stored-visit", TemporalExecutionID: "temporal",
					StepID: "review", Visit: 1, WorkerID: "reviewer",
					ActivityType: "ReviewV1", State: "failed",
				},
			}

			presentDetail(&value, testRegistry(t))

			require.Equal(t, tc.want, value.Visits[0].State)
		})
	}
}

func TestRegisteredPhaseCompletionAndConfiguredPolling(t *testing.T) {
	completeMeasurement := func(_ json.RawMessage, raw json.RawMessage) (stepcontract.Completion, error) {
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
	}
	descriptor := stepcontract.Descriptor{
		Type:     "fixture.measure",
		Contract: stepcontract.Contract{Outcomes: []string{"sampling", "ready"}},
		Phases: []stepcontract.Phase{
			{Activity: "MeasureV1", Name: "sampling", Completion: completeMeasurement},
		},
	}
	registry, err := stepcontract.NewRegistry(descriptor)
	require.NoError(t, err)
	snapshot := presentationSnapshot(t, definition.Step{
		ID: "measure", Worker: "measurement-worker", Type: "fixture.measure",
		Poll: &definition.PollPolicy{Outcome: "sampling"},
	})
	cases := []struct {
		name    string
		outcome string
		reading int
		want    string
	}{
		{name: "poll outcome keeps visit running", outcome: "sampling", reading: 42, want: "running"},
		{name: "final valid measurement completes visit", outcome: "ready", reading: 42, want: "completed"},
		{name: "invalid measurement cannot complete visit", outcome: "ready", reading: 0, want: "running"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			facts, err := json.Marshal(map[string]any{
				"input":  map[string]any{"sample": 42},
				"result": map[string]any{"outcome": tc.outcome, "reading": tc.reading},
			})
			require.NoError(t, err)
			value := Detail{
				Execution: executionmodel.Execution{
					State: "running", ObservationScope: "temporal", AcceptedSnapshot: snapshot,
				},
				TemporalExecutions: []events.TemporalExecution{{ID: "temporal", State: "running"}},
				Visits: []executionmodel.Visit{
					{
						ID: "stored-visit", TemporalExecutionID: "temporal",
						StepID: "measure", Visit: 1, WorkerID: "measurement-worker",
					},
				},
				Attempts: []executionmodel.Attempt{
					{
						VisitID: "stored-visit", TemporalExecutionID: "temporal",
						StepID: "measure", Visit: 1, WorkerID: "measurement-worker",
						ActivityID: "measure/1/1", ActivityType: "MeasureV1",
						State: "completed", Details: facts,
					},
				},
			}

			presentDetail(&value, registry)

			require.Equal(t, tc.want, value.Visits[0].State)
			require.Equal(t, "sampling", value.Attempts[0].Phase)
		})
	}
}

func TestFailedAttemptWithPendingRetryKeepsVisitRunning(t *testing.T) {
	snapshot := presentationSnapshot(t, definition.Step{ID: "implement", Type: "agent.implement"})
	pending := []events.ActivitySnapshot{
		{
			ActivityID: "implement/1/agent", ActivityType: "ImplementV1",
			State: "Scheduled", Attempt: 2,
		},
	}
	value := Detail{
		Execution: executionmodel.Execution{
			State: "running", ObservationScope: "engine", AcceptedSnapshot: snapshot,
		},
		TemporalExecutions: []events.TemporalExecution{
			{ID: "engine", State: "running", PendingActivities: &pending},
		},
		Visits: []executionmodel.Visit{
			{
				ID: "stored-visit", TemporalExecutionID: "engine",
				StepID: "implement", Visit: 1, WorkerID: "coder",
			},
		},
		Attempts: []executionmodel.Attempt{
			{
				VisitID: "stored-visit", TemporalExecutionID: "engine",
				StepID: "implement", Visit: 1, WorkerID: "coder",
				ActivityID: "implement/1/agent", ActivityType: "ImplementV1",
				Attempt: 1, State: "failed",
			},
		},
	}

	presentDetail(&value, testRegistry(t))

	require.Equal(t, "running", value.Visits[0].State, "a pending retry is not a terminal step failure")
}

func TestPresentationCorrelatesAttemptsByPersistedVisitID(t *testing.T) {
	cases := []struct {
		name           string
		attemptVisitID string
		want           string
	}{
		{name: "unrelated visit", attemptVisitID: "another-visit", want: "waiting"},
		{name: "matching persisted visit", attemptVisitID: "stored-visit", want: "running"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			value := Detail{
				Execution: executionmodel.Execution{
					State: "running",
					AcceptedSnapshot: presentationSnapshot(t,
						definition.Step{ID: "implement", Type: "agent.implement"},
					),
				},
				Visits: []executionmodel.Visit{
					{ID: "stored-visit", StepID: "implement", Visit: 1},
				},
				Attempts: []executionmodel.Attempt{
					{VisitID: tc.attemptVisitID, ActivityID: "activity", State: "running"},
				},
			}

			presentDetail(&value, testRegistry(t))

			require.Equal(t, tc.want, value.Visits[0].State, "missing provider metadata must not join unrelated visits")
			require.Equal(t, "stored-visit", value.Visits[0].ID)
		})
	}
}
