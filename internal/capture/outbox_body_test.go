package capture

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/events"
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
			record.Body = events.Body{}
			require.NoError(t, box.AppendContent(ctx, record, "application/x-ndjson", bytes.NewReader(original), int64(size)))
			require.NoError(t, box.Close())
			box, err = OpenOutbox(root, 32<<20)
			require.NoError(t, err)
			defer func(close func() error) { _ = close() }(box.Close) // Best-effort cleanup.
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
	defer func(close func() error) { _ = close() }(box.Close) // Best-effort cleanup.
	record := outboxRecord("body", 1)
	record.Body = events.Body{}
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
	defer func(close func() error) { _ = close() }(box.Close) // Best-effort cleanup.
	record := outboxRecord("body", 1)
	record.Body = events.Body{}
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
	defer func(close func() error) { _ = close() }(box.Close) // Best-effort cleanup.
	records, err := box.Pending(context.Background(), 128, 8<<20)
	require.NoError(t, err)
	require.Equal(t, []events.Record{record}, records)
}

type zeroBody struct{}

func (zeroBody) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func TestOutboxMissingBodyIsQuarantinedAndCountedOnce(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	box, err := OpenOutbox(root, 32<<20)
	require.NoError(t, err)
	record := outboxRecord("missing", 1)
	record.Body = events.Body{}
	require.NoError(t, box.AppendContent(ctx, record, "application/json", io.LimitReader(zeroBody{}, 5<<20), 5<<20))
	require.NoError(t, box.Close())
	bundles, err := filepath.Glob(filepath.Join(root, "pending", "*.bundle"))
	require.NoError(t, err)
	require.Len(t, bundles, 1)
	require.NoError(t, os.Remove(filepath.Join(bundles[0], "body.data")))
	box, err = OpenOutbox(root, 32<<20)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(box.Close) // Best-effort cleanup.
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
	defer func(close func() error) { _ = close() }(box.Close) // Best-effort cleanup.
	record := outboxRecord("body", 1)
	record.Body = events.Body{}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	require.ErrorIs(t, box.AppendContent(canceled, record, "application/json", io.LimitReader(zeroBody{}, 5<<20), 5<<20), context.Canceled)
	require.NoError(t, box.AppendContent(ctx, record, "application/json", io.LimitReader(zeroBody{}, 5<<20), 5<<20))
	require.NoError(t, box.AppendContent(ctx, record, "application/json", io.LimitReader(zeroBody{}, 5<<20), 5<<20))
	require.ErrorIs(t, box.AppendContent(ctx, record, "application/x-ndjson", io.LimitReader(zeroBody{}, 5<<20), 5<<20), events.ErrConflict)
}

func TestOutboxAcknowledgedBundleCleanupRecovers(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission-failure regression requires an unprivileged process; also run on the host")
	}
	ctx := context.Background()
	root := t.TempDir()
	box, err := OpenOutbox(root, 32<<20)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(box.Close) // Best-effort cleanup.
	record := outboxRecord("acked", 1)
	record.Body = events.Body{}
	require.NoError(t, box.AppendContent(ctx, record, "application/json", io.LimitReader(zeroBody{}, 5<<20), 5<<20))
	require.NoError(t, box.Append(ctx, outboxRecord("healthy", 2)))
	entry := box.records["acked"]
	path := filepath.Join(root, "pending", entry.name)
	require.NoError(t, os.Chmod(path, 0500))
	require.Error(t, box.Ack(ctx, []string{"acked"}))
	// The successful rename must already remove the entry from delivery, while
	// bytes whose cleanup failed remain charged to the queue.
	require.NotContains(t, box.records, "acked")
	require.GreaterOrEqual(t, box.used, entry.size)
	renamed, err := filepath.Glob(filepath.Join(root, "pending", ".*"))
	require.NoError(t, err)
	require.Len(t, renamed, 1)
	require.NoError(t, os.Chmod(renamed[0], 0700))
	records, err := box.Pending(ctx, 128, 8<<20)
	require.NoError(t, err)
	require.Len(t, records, 1)
	require.Equal(t, "healthy", records[0].ID)
	require.Equal(t, box.records["healthy"].size, box.used)
	require.NoError(t, box.Close())
	box, err = OpenOutbox(root, 32<<20)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(box.Close) // Best-effort cleanup.
	records, err = box.Pending(ctx, 128, 8<<20)
	require.NoError(t, err)
	require.Len(t, records, 1)
}
func TestOutboxMissingManifestQuarantinesAtStartup(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	box, err := OpenOutbox(root, 32<<20)
	require.NoError(t, err)
	record := outboxRecord("broken", 1)
	record.Body = events.Body{}
	require.NoError(t, box.AppendContent(ctx, record, "application/json", io.LimitReader(zeroBody{}, 5<<20), 5<<20))
	require.NoError(t, box.Append(ctx, outboxRecord("healthy", 2)))
	path := filepath.Join(root, "pending", box.records["broken"].name, "record.json")
	require.NoError(t, box.Close())
	require.NoError(t, os.Remove(path))
	box, err = OpenOutbox(root, 32<<20)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(box.Close) // Best-effort cleanup.
	records, err := box.Pending(ctx, 128, 8<<20)
	require.NoError(t, err)
	require.Len(t, records, 1)
	require.Equal(t, "healthy", records[0].ID)
	retained, err := queuedSize(filepath.Join(root, "quarantine"))
	require.NoError(t, err)
	require.Equal(t, int64(5<<20), retained)
	require.Equal(t, retained+box.records["healthy"].size, box.used)
}
func TestOutboxLiveBodyCorruptionDoesNotBlockDelivery(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	box, err := OpenOutbox(root, 32<<20)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(box.Close) // Best-effort cleanup.
	record := outboxRecord("broken", 1)
	record.Body = events.Body{}
	require.NoError(t, box.AppendContent(ctx, record, "application/json", io.LimitReader(zeroBody{}, 5<<20), 5<<20))
	require.NoError(t, box.Append(ctx, outboxRecord("healthy", 2)))
	path := filepath.Join(root, "pending", box.records["broken"].name, "body.data")
	require.NoError(t, os.WriteFile(path, []byte("corrupt"), 0600))
	probe := &deliveryProbe{originals: map[string]events.Record{}}
	sender, err := NewSender(box, probe)
	require.NoError(t, err)
	require.NoError(t, sender.Deliver(ctx))
	require.Contains(t, probe.originals, "healthy")
	require.NotContains(t, probe.originals, "broken")
	records, err := box.Pending(ctx, 128, 8<<20)
	require.NoError(t, err)
	require.Empty(t, records)
	retained, err := queuedSize(filepath.Join(root, "quarantine"))
	require.NoError(t, err)
	require.Positive(t, retained)
	require.Equal(t, retained, box.used)
}

func TestOutboxInlinePublicationTracksRenameBeforeSyncFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("directory read-permission regression requires an unprivileged process; also run on the host")
	}
	ctx := context.Background()
	root := t.TempDir()
	box, err := OpenOutbox(root, 32<<20)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(box.Close) // Best-effort cleanup.
	pending := filepath.Join(root, "pending")
	require.NoError(t, os.Chmod(pending, 0300))
	t.Cleanup(func() { _ = os.Chmod(pending, 0700) })
	record := outboxRecord("inline", 1)
	require.Error(t, box.Append(ctx, record))
	require.Contains(t, box.records, "inline")
	require.Positive(t, box.used)
	require.NoError(t, os.Chmod(pending, 0700))
	require.NoError(t, box.Append(ctx, record))
	records, err := box.Pending(ctx, 128, 8<<20)
	require.NoError(t, err)
	require.Equal(t, []events.Record{record}, records)
}
