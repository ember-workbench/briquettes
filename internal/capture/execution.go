package capture

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/ember-workbench/briquettes/internal/workspace"
)

// OpenExecutionOutbox opens one worker-wide outbox whose originals live beside
// their execution's workspaces. The existing Sender and its acknowledgement,
// retry and quota semantics are shared across all execution directories.
func OpenExecutionOutbox(root, group, controlDirectory string, capacity int64) (*Outbox, error) {
	if _, err := workspace.ExecutionDirectory(root, "validation", group); err != nil {
		return nil, err
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	box, err := OpenOutbox(controlDirectory, capacity)
	if err != nil {
		return nil, err
	}
	box.executionRoot, box.group = absolute, group
	if err := box.Refresh(context.Background()); err != nil {
		return nil, errors.Join(err, box.Close())
	}
	return box, nil
}

func (b *Outbox) recordDirectory(executionID string) (string, error) {
	location := b.directory
	if b.group != "" {
		group, err := workspace.ExecutionDirectory(b.executionRoot, executionID, b.group)
		if err != nil {
			return "", err
		}
		location = filepath.Join(group, DefaultOutboxDirectory)
	}
	for _, subdirectory := range []string{pendingDirectory, quarantineDirectory} {
		if err := os.MkdirAll(filepath.Join(location, subdirectory), directoryPermissions); err != nil {
			return "", err
		}
	}
	return location, nil
}

type emptyCloser struct{}

func (emptyCloser) Close() error { return nil }

func (b *Outbox) readState(ctx context.Context) (io.Closer, error) {
	if b.executionRoot == "" {
		return emptyCloser{}, nil
	}
	return workspace.AcquireStateRead(ctx, b.executionRoot)
}

// Refresh reindexes restored files once at activity admission, rather than
// rescanning pending contents for each observed agent message. Callers serialize
// it with appends/delivery through the same outbox mutex and transfer lock.
func (b *Outbox) Refresh(ctx context.Context) error {
	state, err := b.readState(ctx)
	if err != nil {
		return err
	}
	defer func(close func() error) { _ = close() }(state.Close) // Best-effort cleanup.
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lock == nil {
		return os.ErrClosed
	}
	b.records = make(map[string]queuedRecord)
	b.garbage = make(map[string]int64)
	b.used, b.position = 0, 0
	if b.group == "" {
		return b.recover()
	}
	directory, err := os.Open(filepath.Join(b.executionRoot, workspace.ExecutionsDirectory))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func(close func() error) { _ = close() }(directory.Close) // Best-effort cleanup.
	const scanBatch = 64
	for {
		entries, readErr := directory.ReadDir(scanBatch)
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			if !entry.IsDir() {
				continue
			}
			group, err := workspace.ExecutionDirectory(b.executionRoot, entry.Name(), b.group)
			if err != nil {
				return err
			}
			location := filepath.Join(group, DefaultOutboxDirectory)
			if _, err := os.Stat(location); errors.Is(err, os.ErrNotExist) {
				continue
			} else if err != nil {
				return err
			}
			if err := b.recoverDirectory(location); err != nil {
				return fmt.Errorf("recover execution outbox: %w", err)
			}
		}
		if errors.Is(readErr, io.EOF) {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}
