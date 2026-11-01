package capture

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/events"
)

func outboxRecord(id string, sequence int64) events.Record {
	return events.Record{EnvelopeVersion: 2, ID: id, ExecutionID: "job", Source: "worker", Format: "output.chunk", FormatVersion: "1", CapturedAt: time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC), Sequence: sequence, Body: events.InlineBody([]byte("captured output"))}
}

func TestOutboxSurvivesRestartAndDeletesOnlyAcknowledgedRecords(t *testing.T) {
	ctx := context.Background()
	directory := t.TempDir()
	box, err := OpenOutbox(directory, 1048576)
	require.NoError(t, err)
	require.NoError(t, box.Append(ctx, outboxRecord("second-by-name", 1)))
	require.NoError(t, box.Append(ctx, outboxRecord("first-by-name", 2)))
	require.NoError(t, box.Append(ctx, outboxRecord("second-by-name", 1)))
	require.NoError(t, box.Close())
	restarted, err := OpenOutbox(directory, 1048576)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(restarted.Close) // Best-effort cleanup.
	pending, err := restarted.Pending(ctx, 128, 4194304)
	require.NoError(t, err)
	require.Len(t, pending, 2)
	require.Equal(t, "second-by-name", pending[0].ID)
	require.Equal(t, "first-by-name", pending[1].ID)
	require.NoError(t, restarted.Ack(ctx, []string{"second-by-name"}))
	pending, err = restarted.Pending(ctx, 128, 4194304)
	require.NoError(t, err)
	require.Len(t, pending, 1)
	require.Equal(t, "first-by-name", pending[0].ID)
}

func TestOutboxBoundsCapacityAndRejectsConflictingIdentity(t *testing.T) {
	ctx := context.Background()
	box, err := OpenOutbox(t.TempDir(), 1024)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(box.Close) // Best-effort cleanup.
	record := outboxRecord("one", 1)
	require.NoError(t, box.Append(ctx, record))
	changed := record
	changed.Body = events.InlineBody([]byte("different"))
	require.ErrorIs(t, box.Append(ctx, changed), events.ErrConflict)
	large := outboxRecord("large", 2)
	large.Body = events.InlineBody(make([]byte, 1024))
	require.ErrorIs(t, box.Append(ctx, large), ErrCapacity)
	pending, err := box.Pending(ctx, 1, 4194304)
	require.NoError(t, err)
	require.Len(t, pending, 1)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	require.ErrorIs(t, box.Append(canceled, outboxRecord("canceled", 3)), context.Canceled)
}

func TestOutboxOwnsItsDirectoryAndRecoversPartialFiles(t *testing.T) {
	directory := t.TempDir()
	box, err := OpenOutbox(directory, 1048576)
	require.NoError(t, err)
	_, err = OpenOutbox(directory, 1048576)
	require.Error(t, err)
	require.NoError(t, box.Close())
	require.NoError(t, os.WriteFile(filepath.Join(directory, "pending", ".record-abandoned"), []byte("partial"), 0600))
	reopened, err := OpenOutbox(directory, 1048576)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(reopened.Close) // Best-effort cleanup.
	pending, err := reopened.Pending(context.Background(), 128, 4194304)
	require.NoError(t, err)
	require.Empty(t, pending)
	_, err = os.Stat(filepath.Join(directory, "pending", ".record-abandoned"))
	require.True(t, os.IsNotExist(err))
}

func TestOutboxReportsUnwritableStorageWithoutLosingQueuedRecords(t *testing.T) {
	directory := t.TempDir()
	box, err := OpenOutbox(directory, 1048576)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(box.Close) // Best-effort cleanup.
	ctx := context.Background()
	require.NoError(t, box.Append(ctx, outboxRecord("kept", 1)))
	require.NoError(t, os.Rename(filepath.Join(directory, "pending"), filepath.Join(directory, "saved")))
	require.NoError(t, os.WriteFile(filepath.Join(directory, "pending"), nil, 0600))
	require.Error(t, box.Append(ctx, outboxRecord("failed", 2)))
	require.NoError(t, os.Remove(filepath.Join(directory, "pending")))
	require.NoError(t, os.Rename(filepath.Join(directory, "saved"), filepath.Join(directory, "pending")))
	pending, err := box.Pending(ctx, 128, 4194304)
	require.NoError(t, err)
	require.Len(t, pending, 1)
	require.Equal(t, "kept", pending[0].ID)
	pending, err = box.Pending(ctx, 128, 1)
	require.NoError(t, err)
	require.Empty(t, pending)
}

func TestOutboxQuarantinesCorruptionWithoutBlockingHealthyRecords(t *testing.T) {
	directory := t.TempDir()
	box, err := OpenOutbox(directory, 1048576)
	require.NoError(t, err)
	ctx := context.Background()
	require.NoError(t, box.Append(ctx, outboxRecord("one", 1)))
	require.NoError(t, box.Append(ctx, outboxRecord("two", 2)))
	files, err := os.ReadDir(filepath.Join(directory, "pending"))
	require.NoError(t, err)
	require.Len(t, files, 2)
	require.NoError(t, os.WriteFile(filepath.Join(directory, "pending", files[0].Name()), []byte("corrupt"), 0600))
	pending, err := box.Pending(ctx, 128, 4194304)
	require.NoError(t, err)
	require.Len(t, pending, 1)
	require.Equal(t, "two", pending[0].ID)
	require.NoError(t, box.Close())
	reopened, err := OpenOutbox(directory, 1048576)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(reopened.Close) // Best-effort cleanup.
	quarantined, err := os.ReadDir(filepath.Join(directory, "quarantine"))
	require.NoError(t, err)
	require.Len(t, quarantined, 1)
}
