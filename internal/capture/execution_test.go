package capture

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/stretchr/testify/require"
)

func TestExecutionOutboxKeepsWorkerWideQuota(t *testing.T) {
	ctx := context.Background()
	first, second := outboxRecord("one", 1), outboxRecord("two", 1)
	second.ExecutionID = "another"
	one, _ := json.Marshal(first)
	two, _ := json.Marshal(second)
	box, err := OpenExecutionOutbox(t.TempDir(), "development", t.TempDir(), int64(len(one)+len(two)-1))
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(box.Close) // Best-effort cleanup.
	require.NoError(t, box.Append(ctx, first))
	require.ErrorIs(t, box.Append(ctx, second), ErrCapacity)
	require.NoError(t, box.Ack(ctx, []string{"one"}))
	require.NoError(t, box.Append(ctx, second))
}

func TestExecutionOutboxUsesExistingSenderAfterTransfer(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	box, err := OpenExecutionOutbox(root, "development", t.TempDir(), 1048576)
	require.NoError(t, err)
	require.NoError(t, box.Append(ctx, outboxRecord("one", 1)))
	require.NoError(t, box.Close())
	source := filepath.Join(root, "executions", "job", "development")
	destination := t.TempDir()
	require.NoError(t, os.CopyFS(filepath.Join(destination, "executions", "job", "development"), os.DirFS(source)))
	restored, err := OpenExecutionOutbox(destination, "development", t.TempDir(), 1048576)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(restored.Close) // Best-effort cleanup.
	store, err := artifact.New(t.TempDir())
	require.NoError(t, err)
	client := &deliveryProbe{store: store, originals: make(map[string]events.Record)}
	sender, err := NewSender(restored, client)
	require.NoError(t, err)
	require.NoError(t, sender.Deliver(ctx))
	require.Contains(t, client.originals, "one")
	records, err := restored.Pending(ctx, 128, 4194304)
	require.NoError(t, err)
	require.Empty(t, records)
}
