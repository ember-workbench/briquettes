package history

import (
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestProviderIdentityTuplesAreStableAndUnambiguous(t *testing.T) {
	first := ExecutionID("namespace", "job", "run")
	require.Len(t, first, 64)
	require.Equal(t, first, ExecutionID("namespace", "job", "run"))
	require.NotEqual(t, first, ExecutionID("other", "job", "run"))
	require.NotEqual(t, ExecutionID("a", "bc", "d"), ExecutionID("ab", "c", "d"))
	require.NotEqual(t, AttemptID("n", "job", "run", "step/1", 1), AttemptID("n", "job", "run", "step/1", 2))
}

func TestRecordValidationRequiresExactBodyAndBoundedEnvelope(t *testing.T) {
	record := Record{EnvelopeVersion: 1, ID: "record", Correlation: Correlation{RunID: "job"}, Source: SourceWorker, Format: "session.started", FormatVersion: "1", Sequence: 1, CapturedAt: time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC), Body: InlineBody([]byte{0xff, 0, 10})}
	require.NoError(t, record.Validate())
	record.Body.Size = 4
	require.ErrorIs(t, record.Validate(), ErrInvalid)
	record.Body = InlineBody(make([]byte, 4194305))
	require.ErrorIs(t, record.Validate(), ErrTooLarge)
	record.Body = Body{Size: 1}
	require.ErrorIs(t, record.Validate(), ErrInvalid)
}
