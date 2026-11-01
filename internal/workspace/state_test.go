package workspace

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestTransferWaitsForWorkspaceWriter(t *testing.T) {
	root := t.TempDir()
	manager, err := New(root, "development")
	require.NoError(t, err)
	lease, err := manager.Acquire(context.Background(), ID{ExecutionID: "job", Group: "development", Name: "working"})
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(lease.Close) // Best-effort cleanup.
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	lock, err := AcquireStateWrite(ctx, root)
	if lock != nil {
		if err := lock.Close(); err != nil {
			t.Fatal(err)
		}
	}
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.NoError(t, lease.Close())
	lock, err = AcquireStateWrite(context.Background(), root)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(lock.Close) // Best-effort cleanup.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel2()
	_, err = manager.Acquire(ctx2, ID{ExecutionID: "job", Group: "development", Name: "working"})
	require.ErrorIs(t, err, context.DeadlineExceeded)
}
