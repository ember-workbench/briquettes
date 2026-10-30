package rest

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/events/transport"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

func TestExecutionAndTemporalIdentitiesStayDistinctOnWire(t *testing.T) {
	const temporalID = "acd0ccde1ea50682297cf10d72a4b47c02f2d7dd3d8bf35987fe10f6fe7b2558"
	reference := events.TemporalReference{Namespace: "namespace", WorkflowID: "application", RunID: "sdk-run"}
	record := events.Record{EnvelopeVersion: 2, ID: "source-record", ExecutionID: "application", TemporalExecutionID: temporalID, Temporal: &reference, Source: "worker", Format: "output.chunk", FormatVersion: "1", CapturedAt: time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC), Sequence: 1, Body: events.InlineBody([]byte("source"))}
	require.NoError(t, record.Validate())
	wireRecord := transport.ToRecord(record)
	encoded, err := json.Marshal(wireRecord)
	require.NoError(t, err)
	var source map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(encoded, &source))
	require.JSONEq(t, `"application"`, string(source["execution_id"]))
	require.JSONEq(t, `"acd0ccde1ea50682297cf10d72a4b47c02f2d7dd3d8bf35987fe10f6fe7b2558"`, string(source["temporal_execution_id"]))
	require.NotContains(t, source, "run_id")
	require.JSONEq(t, `{"namespace":"namespace","workflow_id":"application","run_id":"sdk-run"}`, string(source["temporal"]))
	restored, err := transport.FromRecord(wireRecord)
	require.NoError(t, err)
	require.NoError(t, restored.Validate())
	require.Equal(t, "sdk-run", restored.Temporal.RunID)
	detail := toWireDetail(executionapp.Detail{Execution: executionmodel.Execution{ID: "application", State: "running"}, TemporalExecutions: []events.TemporalExecution{{ID: temporalID, ExecutionID: "application", Temporal: reference, State: "running", CollectionStatus: "collecting"}}})
	encoded, err = json.Marshal(detail)
	require.NoError(t, err)
	var view struct {
		Execution          map[string]json.RawMessage   `json:"execution"`
		TemporalExecutions []map[string]json.RawMessage `json:"temporal_executions"`
	}
	require.NoError(t, json.Unmarshal(encoded, &view))
	require.JSONEq(t, `"application"`, string(view.Execution["execution_id"]))
	require.Len(t, view.TemporalExecutions, 1)
	require.JSONEq(t, string(source["temporal_execution_id"]), string(view.TemporalExecutions[0]["temporal_execution_id"]))
	require.JSONEq(t, string(source["temporal"]), string(view.TemporalExecutions[0]["temporal"]))
	require.NotContains(t, string(encoded), `"run":`)
}
