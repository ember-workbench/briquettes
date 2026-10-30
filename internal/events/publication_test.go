package events

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPublicationBindsPersistedIdentityAndDerivedVisit(t *testing.T) {
	captured := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	received := captured.Add(time.Second)
	record := Record{ID: "original", ExecutionID: "application", AttemptID: "trusted", StepID: "input-step", Visit: 1, Sequence: 7, Source: "temporal", CapturedAt: captured}
	derived := Event{ExecutionID: "wrong", AttemptID: "derived", StepID: "observed-step", Visit: 2, WorkerID: "worker", Type: "test"}
	event := BindPublication(record, derived, 3, 4, 0, 29, received)
	require.Equal(t, "application", event.ExecutionID)
	require.Equal(t, "trusted", event.AttemptID)
	require.Equal(t, "observed-step", event.StepID)
	require.Equal(t, 2, event.Visit)
	require.Equal(t, "worker", event.WorkerID)
	require.Equal(t, "29", event.Cursor)
	require.Equal(t, EventID("original", 0), event.ID)
	require.Equal(t, 3, event.Generation)
	require.Equal(t, 4, event.TransformVersion)
	require.Equal(t, "original", event.SourceRecordID)
	require.Equal(t, record.Sequence, event.SourceSequence)
	require.Equal(t, "temporal", event.Source)
	require.Equal(t, received, event.ReceivedAt)
	require.Equal(t, &captured, event.OccurredAt)
	require.Empty(t, derived.ID, "normalization must not mutate the transform result")
	record.AttemptID = ""
	require.Equal(t, "derived", BindPublication(record, derived, 3, 4, 0, 29, received).AttemptID)
	derived.OccurredAt = &received
	require.Equal(t, &received, BindPublication(record, derived, 3, 4, 0, 29, received).OccurredAt)
}
