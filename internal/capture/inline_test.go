package capture

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/events"
)

func TestInlineBodyCutoff(t *testing.T) {
	record := outboxRecord("inline", 1)
	record.Body = events.InlineBody(make([]byte, 4194304))
	require.NoError(t, record.Validate())
	box, err := OpenOutbox(t.TempDir(), 32<<20)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(box.Close) // Best-effort cleanup.
	require.NoError(t, box.Append(context.Background(), record))
	record.Body = events.InlineBody(make([]byte, 4194305))
	require.ErrorIs(t, record.Validate(), events.ErrTooLarge)
}
func TestMaxInlineBatch(t *testing.T) {
	box, err := OpenOutbox(t.TempDir(), 32<<20)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(box.Close) // Best-effort cleanup.
	for i, id := range []string{"one", "two"} {
		record := outboxRecord(id, int64(i+1))
		record.Body = events.InlineBody(make([]byte, 4194304))
		require.NoError(t, box.Append(context.Background(), record))
	}
	records, err := box.Pending(context.Background(), 128, 8<<20)
	require.NoError(t, err)
	require.Len(t, records, 1)
}
