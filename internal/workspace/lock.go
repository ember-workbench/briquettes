//go:build linux || darwin

package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// acquireLock polls a nonblocking flock so cancellation can stop a waiting retry.
// The lock is owned by the open descriptor, not the continued existence of its
// marker file. Cross-node fencing still depends on deployment/storage semantics.
const (
	lockPollInterval = 25 * time.Millisecond
	// StateLockFile lives outside transferable execution directories. All worker
	// writers and the transfer helper coordinate on this stable inode.
	StateLockFile = ".state.lock"
)

// AcquireStateRead permits local activity/capture work while excluding transfers.
// The caller closes the returned descriptor after all writers have stopped.
func AcquireStateRead(ctx context.Context, root string) (*os.File, error) {
	return stateLock(ctx, root, syscall.LOCK_SH)
}

// AcquireStateWrite waits for local writers to finish before restore/save/cleanup.
func AcquireStateWrite(ctx context.Context, root string) (*os.File, error) {
	return stateLock(ctx, root, syscall.LOCK_EX)
}

func stateLock(ctx context.Context, root string, mode int) (*os.File, error) {
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	return acquireFileLock(ctx, filepath.Join(root, StateLockFile), mode)
}

func acquireLock(ctx context.Context, path string) (*os.File, error) {
	return acquireFileLock(ctx, path, syscall.LOCK_EX)
}

func acquireFileLock(ctx context.Context, path string, mode int) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	ticker := time.NewTicker(lockPollInterval)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			_ = file.Close() // Best-effort cleanup after an earlier failure.
			return nil, err
		}
		err := syscall.Flock(int(file.Fd()), mode|syscall.LOCK_NB)
		if err == nil {
			return file, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
			_ = file.Close() // Best-effort cleanup after an earlier failure.
			return nil, err
		}
		select {
		case <-ctx.Done():
			_ = file.Close() // Best-effort cleanup after an earlier failure.
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}
