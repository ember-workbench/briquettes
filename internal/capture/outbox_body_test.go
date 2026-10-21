package capture

import (
	"bytes"
	"context"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/stretchr/testify/require"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestOutboxBodyRecovery(t *testing.T) {
	for _, size := range []int{512 << 10, 4 << 20, 4<<20 + 1, 8 << 20} {
		t.Run(string(rune(size)), func(t *testing.T) {
			ctx := context.Background()
			root := t.TempDir()
			box, err := OpenOutbox(root, 32<<20)
			require.NoError(t, err)
			original := bytes.Repeat([]byte{0xff}, size)
			record := outboxRecord("body", 1)
			record.Body = history.Body{}
			require.NoError(t, box.AppendContent(ctx, record, "application/x-ndjson", bytes.NewReader(original), int64(size)))
			require.NoError(t, box.Close())
			box, err = OpenOutbox(root, 32<<20)
			require.NoError(t, err)
			defer box.Close()
			records, err := box.Pending(ctx, 128, 8<<20)
			require.NoError(t, err)
			require.Len(t, records, 1)
			reader, staged, err := box.OpenBody(ctx, "body")
			require.NoError(t, err)
			require.Equal(t, size > 4<<20, staged)
			if staged {
				actual, err := io.ReadAll(reader)
				require.NoError(t, err)
				require.NoError(t, reader.Close())
				require.Equal(t, original, actual)
			} else {
				require.Equal(t, original, *records[0].Body.Inline)
			}
		})
	}
}
func TestOutboxBodyQuota(t *testing.T) {
	ctx := context.Background()
	box, err := OpenOutbox(t.TempDir(), 6<<20)
	require.NoError(t, err)
	defer box.Close()
	record := outboxRecord("body", 1)
	record.Body = history.Body{}
	require.ErrorIs(t, box.AppendContent(ctx, record, "application/json", io.LimitReader(zeroBody{}, 8<<20), 8<<20), ErrCapacity)
	for _, source := range []io.Reader{bytes.NewReader([]byte("short")), io.LimitReader(zeroBody{}, 5<<20+1)} {
		require.Error(t, box.AppendContent(ctx, record, "application/json", source, 5<<20))
	}
	records, err := box.Pending(ctx, 128, 8<<20)
	require.NoError(t, err)
	require.Empty(t, records)
	require.NoError(t, box.AppendContent(ctx, record, "application/json", io.LimitReader(zeroBody{}, 5<<20), 5<<20))
	require.NoError(t, box.Quarantine(ctx, "body"))
	require.ErrorIs(t, box.AppendContent(ctx, record, "application/json", io.LimitReader(zeroBody{}, 5<<20), 5<<20), ErrCapacity)
}
func TestOutboxBodyAcknowledgement(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	box, err := OpenOutbox(root, 32<<20)
	require.NoError(t, err)
	defer box.Close()
	record := outboxRecord("body", 1)
	record.Body = history.Body{}
	require.NoError(t, box.AppendContent(ctx, record, "application/json", io.LimitReader(zeroBody{}, 5<<20), 5<<20))
	require.NoError(t, box.Ack(ctx, []string{"unknown"}))
	records, err := box.Pending(ctx, 128, 8<<20)
	require.NoError(t, err)
	require.Len(t, records, 1)
	require.NoError(t, box.Ack(ctx, []string{"body"}))
	entries, err := os.ReadDir(filepath.Join(root, "pending"))
	require.NoError(t, err)
	require.Empty(t, entries)
}
func TestOutboxLegacyRecovery(t *testing.T) {
	root := t.TempDir()
	box, err := OpenOutbox(root, 32<<20)
	require.NoError(t, err)
	record := outboxRecord("legacy", 1)
	require.NoError(t, box.Append(context.Background(), record))
	require.NoError(t, box.Close())
	box, err = OpenOutbox(root, 32<<20)
	require.NoError(t, err)
	defer box.Close()
	records, err := box.Pending(context.Background(), 128, 8<<20)
	require.NoError(t, err)
	require.Equal(t, []history.Record{record}, records)
}

type zeroBody struct{}

func (zeroBody) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func TestOutboxMissingBodyIsQuarantinedAndCountedOnce(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	box, err := OpenOutbox(root, 32<<20)
	require.NoError(t, err)
	record := outboxRecord("missing", 1)
	record.Body = history.Body{}
	require.NoError(t, box.AppendContent(ctx, record, "application/json", io.LimitReader(zeroBody{}, 5<<20), 5<<20))
	require.NoError(t, box.Close())
	bundles, err := filepath.Glob(filepath.Join(root, "pending", "*.bundle"))
	require.NoError(t, err)
	require.Len(t, bundles, 1)
	require.NoError(t, os.Remove(filepath.Join(bundles[0], "body.data")))
	box, err = OpenOutbox(root, 32<<20)
	require.NoError(t, err)
	defer box.Close()
	records, err := box.Pending(ctx, 128, 8<<20)
	require.NoError(t, err)
	require.Empty(t, records)
	actual, err := queuedSize(filepath.Join(root, "quarantine"))
	require.NoError(t, err)
	require.Equal(t, actual, box.used)
}
func TestOutboxBodyCancellationAndConflict(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	box, err := OpenOutbox(root, 32<<20)
	require.NoError(t, err)
	defer box.Close()
	record := outboxRecord("body", 1)
	record.Body = history.Body{}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	require.ErrorIs(t, box.AppendContent(canceled, record, "application/json", io.LimitReader(zeroBody{}, 5<<20), 5<<20), context.Canceled)
	require.NoError(t, box.AppendContent(ctx, record, "application/json", io.LimitReader(zeroBody{}, 5<<20), 5<<20))
	require.NoError(t, box.AppendContent(ctx, record, "application/json", io.LimitReader(zeroBody{}, 5<<20), 5<<20))
	require.ErrorIs(t, box.AppendContent(ctx, record, "application/x-ndjson", io.LimitReader(zeroBody{}, 5<<20), 5<<20), history.ErrConflict)
}
