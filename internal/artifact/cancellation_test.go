package artifact

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenReaderStopsWhenRequestIsCanceled(t *testing.T) {
	store, err := New(t.TempDir())
	require.NoError(t, err)
	ref, err := store.Put(context.Background(), "job", "text/plain", strings.NewReader("report contents"))
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reader, err := store.Open(ctx, "job", ref)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(reader.Close) // Best-effort cleanup.
	cancel()
	count, err := reader.Read(make([]byte, 4))
	require.Zero(t, count)
	require.ErrorIs(t, err, context.Canceled)
}
