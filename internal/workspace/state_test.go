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
	defer lease.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	lock, err := AcquireStateWrite(ctx, root)
	if lock != nil {
		lock.Close()
	}
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.NoError(t, lease.Close())
	lock, err = AcquireStateWrite(context.Background(), root)
	require.NoError(t, err)
	defer lock.Close()
	ctx2, cancel2 := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel2()
	_, err = manager.Acquire(ctx2, ID{ExecutionID: "job", Group: "development", Name: "working"})
	require.ErrorIs(t, err, context.DeadlineExceeded)
}
