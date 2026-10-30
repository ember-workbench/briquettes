package executions

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/events"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

func persistedVisitDetail() Detail {
	return Detail{
		Execution: executionmodel.Execution{
			ID: "execution", State: "running", ObservationScope: "new",
			ExecutionProgress: &executionmodel.Progress{Step: "implement", Visit: 1},
		},
		Visits: []executionmodel.Visit{
			{
				ID: "opaque-old", TemporalExecutionID: "old",
				StepID: "implement", Visit: 1, State: "failed",
			},
			{
				ID: "opaque-current", TemporalExecutionID: "new",
				StepID: "implement", Visit: 1, State: "running",
			},
		},
		Attempts: []executionmodel.Attempt{
			{ID: "attempt", VisitID: "opaque-current"},
		},
		Sessions: []events.Session{
			{ID: "first", VisitID: "opaque-current", CaptureComplete: true},
			{ID: "retry", VisitID: "opaque-current", CaptureComplete: true},
		},
	}
}

func TestApplicationStateUsesPersistedVisitRelationships(t *testing.T) {
	state := applicationState(persistedVisitDetail())

	require.Len(t, state.Visits, 2)
	require.Equal(t, "opaque-current", state.CurrentVisitID)
	require.Equal(t, "opaque-current", state.Attempts[0].VisitID)
	require.Equal(t, "opaque-current", state.Sessions[0].VisitID)
	require.Equal(t, state.Sessions[0].VisitID, state.Sessions[1].VisitID)
}

func TestApplicationStateRetainsRelationshipsWithoutProviderMetadata(t *testing.T) {
	detail := persistedVisitDetail()
	detail.Execution.ObservationScope = ""
	detail.Execution.ExecutionProgress = nil
	for i := range detail.Visits {
		detail.Visits[i].TemporalExecutionID = ""
	}

	state := applicationState(detail)

	require.Equal(t, "opaque-current", state.Visits[1].ID)
	require.Equal(t, "opaque-current", state.Attempts[0].VisitID)
	require.Equal(t, "opaque-current", state.Sessions[0].VisitID)
	require.Empty(t, state.CurrentVisitID)
}

func progressAndPendingDetail() Detail {
	pending := []PendingOperation{
		{StepID: "implement", Visit: 1, State: "running"},
	}
	return Detail{
		Execution: executionmodel.Execution{
			ID: "execution", State: "running", ObservationScope: "current",
			ExecutionProgress: &executionmodel.Progress{Step: "implement", Visit: 1},
		},
		TemporalExecutions: []events.TemporalExecution{{ID: "current"}},
		Sessions: []events.Session{
			{
				ID: "session",
				Correlation: events.Correlation{
					TemporalExecutionID: "current", StepID: "implement", Visit: 1,
				},
			},
		},
		PendingOperations: map[string]*[]PendingOperation{"current": &pending},
	}
}

func TestApplicationStateDoesNotInventVisitsFromObservations(t *testing.T) {
	state := applicationState(progressAndPendingDetail())

	require.Empty(t, state.Visits)
	require.Empty(t, state.CurrentVisitID)
	require.Empty(t, state.Sessions[0].VisitID)
	require.Empty(t, state.PendingOperations[0].VisitID)
	require.NotNil(t, state.Execution.ExecutionProgress)
}

func TestApplicationStateResolvesProgressAndPendingToPersistedVisit(t *testing.T) {
	detail := progressAndPendingDetail()
	detail.Visits = []executionmodel.Visit{
		{
			ID: "stored-visit", TemporalExecutionID: "current",
			StepID: "implement", Visit: 1,
		},
	}

	state := applicationState(detail)

	require.Equal(t, "stored-visit", state.CurrentVisitID)
	require.Equal(t, "stored-visit", state.PendingOperations[0].VisitID)
}

func TestApplicationStateIncompleteCaptureHidesCollectorDiagnostics(t *testing.T) {
	detail := Detail{
		Execution: executionmodel.Execution{ID: "execution", State: "completed"},
		TemporalExecutions: []events.TemporalExecution{
			{
				ID: "private", CollectionStatus: "unavailable",
				CollectionError: "Temporal namespace private failed",
			},
		},
	}

	state := applicationState(detail)
	encoded, err := json.Marshal(state)
	require.NoError(t, err)
	require.Equal(t, "incomplete", state.ObservationStatus)
	require.NotContains(t, string(encoded), "namespace")
	require.NotContains(t, string(encoded), "private")
}

func TestApplicationStateOrdersOnlyPersistedVisits(t *testing.T) {
	detail := Detail{
		Visits:     []executionmodel.Visit{{ID: "second"}, {ID: "first"}},
		VisitOrder: []string{"first", "second"},
	}

	state := applicationState(detail)

	require.Equal(t, []string{"first", "second"}, []string{state.Visits[0].ID, state.Visits[1].ID})
}

func TestCaptureFinalizationDoesNotReportAFalseGap(t *testing.T) {
	for _, sessionState := range []string{"running", "exited", "accepted", "rejected"} {
		t.Run(sessionState, func(t *testing.T) {
			detail := Detail{
				Execution: executionmodel.Execution{ID: "execution", State: "running"},
				Sessions:  []events.Session{{ID: "session", State: sessionState}},
			}

			state := applicationState(detail)

			require.Equal(t, "collecting", state.ObservationStatus)
			require.Empty(t, state.Sessions[0].Diagnostic)
		})
	}
}

func TestCaptureStatusUsesCaptureEvidenceRatherThanAgentOutcome(t *testing.T) {
	cases := []struct {
		name    string
		session events.Session
		want    string
	}{
		{
			name: "rejected response is still being captured",
			session: events.Session{
				State: "rejected", Diagnostic: "response validation failed",
			},
			want: "capturing",
		},
		{
			name:    "finished capture without completion is incomplete",
			session: events.Session{State: "accepted", CaptureFinished: true},
			want:    "incomplete",
		},
		{
			name:    "degraded capture is incomplete while agent runs",
			session: events.Session{State: "running", CaptureDegraded: true},
			want:    "incomplete",
		},
		{
			name: "finished complete capture",
			session: events.Session{
				State: "accepted", CaptureComplete: true, CaptureFinished: true,
			},
			want: "complete",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			detail := Detail{
				Execution: executionmodel.Execution{ID: "execution", State: "running"},
				Sessions:  []events.Session{tc.session},
			}

			state := applicationState(detail)

			require.Equal(t, tc.want, state.Sessions[0].CaptureStatus)
			if tc.want == "capturing" {
				require.Empty(t, state.Sessions[0].Diagnostic)
				require.Equal(t, "collecting", state.ObservationStatus)
			}
		})
	}
}

func TestLiveProgressDoesNotOverwritePersistedTerminalVisit(t *testing.T) {
	detail := Detail{
		Execution: executionmodel.Execution{
			ID: "execution", State: "running", ObservationScope: "current",
			ExecutionProgress: &executionmodel.Progress{Step: "implement", Visit: 1},
		},
		Visits: []executionmodel.Visit{
			{
				ID: "stored-visit", TemporalExecutionID: "current",
				StepID: "implement", Visit: 1, State: "completed",
			},
		},
	}

	state := applicationState(detail)

	require.Equal(t, "stored-visit", state.CurrentVisitID)
	require.Equal(t, "completed", state.Visits[0].State)
}
