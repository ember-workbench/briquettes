package rest

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	"github.com/ember-workbench/briquettes/internal/events"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

func TestBrowserDetailContainsApplicationIdentityOnly(t *testing.T) {
	detail := executionapp.Detail{
		Execution: executionmodel.Execution{
			ID: "application", State: "running",
			AcceptedSnapshot: json.RawMessage(`{"private_config":"secret"}`),
		},
		TemporalExecutions: []events.TemporalExecution{
			{
				ID: "engine-execution", ExecutionID: "application",
				Temporal: events.TemporalReference{
					Namespace: "private-namespace", WorkflowID: "application", RunID: "sdk-run",
				},
				State: "running", CollectionStatus: "collecting",
			},
		},
		Visits: []executionmodel.Visit{
			{
				ID: "stored-visit", TemporalExecutionID: "engine-execution",
				StepID: "implement", Visit: 1, WorkerID: "coder",
				Operation: "agent.implement", State: "running",
			},
		},
	}
	repository := identityRepository{detail: detail}
	queries := executionapp.NewQueries(repository, nil, nil)

	state, err := queries.State(context.Background(), "application")
	require.NoError(t, err)
	encoded, err := json.Marshal(toWireDetail(state))
	require.NoError(t, err)

	for _, private := range []string{"temporal", "sdk-run", "private-namespace", "private_config", "accepted_snapshot"} {
		require.NotContains(t, string(encoded), private)
	}
	var body map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(encoded, &body))
	require.Contains(t, body, "visits")
}

type identityRepository struct {
	executionapp.QueryRepository
	detail executionapp.Detail
}

func (r identityRepository) Detail(context.Context, string) (executionapp.Detail, error) {
	return r.detail, nil
}

func TestBrowserOutputUsesStoredVisitIdentityWithoutProviderMetadata(t *testing.T) {
	correlation := events.Correlation{
		ExecutionID: "execution", StepID: "step", Visit: 1,
	}
	event := events.Event{
		VisitID: "opaque-stored", Correlation: correlation,
	}
	source := events.SourceDetail{
		VisitID: "opaque-stored",
		Record:  events.Record{Correlation: correlation},
	}

	wireEvent := toWireEvent(event)
	wireSource := toWireOutputSource(source)

	require.Equal(t, "opaque-stored", *wireEvent.VisitId)
	require.Equal(t, "opaque-stored", *wireSource.VisitId)
}

func TestBrowserOutputDoesNotReconstructMissingVisitRelationships(t *testing.T) {
	correlation := events.Correlation{
		ExecutionID: "execution", TemporalExecutionID: "internal-scope",
		StepID: "step", Visit: 1,
	}
	event := events.Event{Correlation: correlation}
	source := events.SourceDetail{Record: events.Record{Correlation: correlation}}

	wireEvent := toWireEvent(event)
	wireSource := toWireOutputSource(source)

	require.Nil(t, wireEvent.VisitId)
	require.Nil(t, wireSource.VisitId)
}
