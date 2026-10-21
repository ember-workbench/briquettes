package capture

import (
	"context"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestInlineBodyCutoff(t *testing.T) {
	record := outboxRecord("inline", 1)
	record.Body = history.InlineBody(make([]byte, 4194304))
	require.NoError(t, record.Validate())
	box, err := OpenOutbox(t.TempDir(), 32<<20)
	require.NoError(t, err)
	defer box.Close()
	require.NoError(t, box.Append(context.Background(), record))
	record.Body = history.InlineBody(make([]byte, 4194305))
	require.ErrorIs(t, record.Validate(), history.ErrTooLarge)
}
func TestMaxInlineBatch(t *testing.T) {
	box, err := OpenOutbox(t.TempDir(), 32<<20)
	require.NoError(t, err)
	defer box.Close()
	for i, id := range []string{"one", "two"} {
		record := outboxRecord(id, int64(i+1))
		record.Body = history.InlineBody(make([]byte, 4194304))
		require.NoError(t, box.Append(context.Background(), record))
	}
	records, err := box.Pending(context.Background(), 128, 8<<20)
	require.NoError(t, err)
	require.Len(t, records, 1)
}
