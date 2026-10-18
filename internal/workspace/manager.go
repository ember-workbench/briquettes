package workspace

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ember-workbench/briquettes/internal/contracts"
)

// Manager owns one workflow-assigned workspace storage root. It never infers
// identity from a pod name or deletes a workspace during an activity retry.
type Manager struct{ root, owner string }

// Lease holds the workspace’s OS file lock. Callers must finish or stop writable
// subprocesses before closing it, so a retry cannot overlap an old writer.
type Lease struct {
	path string
	lock *os.File
}

// New binds a storage root to one workflow-declared workspace owner. The caller must
// provide durable storage and enforce its access/fencing across worker instances.
func New(root, owner string) (*Manager, error) {
	if !contracts.ValidJobID(owner) {
		return nil, fmt.Errorf("invalid workspace owner")
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absolute, 0700); err != nil {
		return nil, err
	}
	return &Manager{root: absolute, owner: owner}, nil
}

func (m *Manager) Owner() string { return m.owner }

// Acquire waits for exclusive access and verifies the saved workspace identity.
// Existing files are retained; an established but missing checkout is an error,
// not permission to silently recreate lost work.
func (m *Manager) Acquire(ctx context.Context, id contracts.WorkspaceID) (*Lease, error) {
	if !contracts.ValidJobID(id.JobID) || id.OwnerID != m.owner || !contracts.ValidJobID(id.StepID) || id.Visit < 1 {
		return nil, fmt.Errorf("workspace identity does not match worker owner")
	}
	dir := visitDirectory(m.root, id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock, err := acquireLock(ctx, filepath.Join(dir, LockFile))
	if err != nil {
		return nil, err
	}
	lease := &Lease{path: filepath.Join(dir, WorkspaceDirectory), lock: lock}
	marker := filepath.Join(dir, IdentityFile)
	data, err := os.ReadFile(marker)
	if os.IsNotExist(err) {
		entries, readErr := os.ReadDir(dir)
		if readErr != nil {
			lease.Close()
			return nil, readErr
		}
		for _, entry := range entries {
			if entry.Name() != LockFile {
				lease.Close()
				return nil, fmt.Errorf("established workspace identity is unavailable")
			}
		}
		data, _ = json.Marshal(id)
		file, createErr := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if createErr != nil {
			lease.Close()
			return nil, createErr
		}
		_, err = file.Write(data)
		if err == nil {
			err = file.Sync()
		}
		closeErr := file.Close()
		if err == nil {
			err = closeErr
		}
	} else if err == nil {
		var saved contracts.WorkspaceID
		err = json.Unmarshal(data, &saved)
		if err == nil && saved != id {
			err = fmt.Errorf("workspace identity changed")
		}
		if err == nil {
			info, statErr := os.Stat(lease.path)
			if statErr != nil || !info.IsDir() {
				err = fmt.Errorf("established workspace is unavailable: %s", lease.path)
			}
		}
	}
	if err != nil {
		lease.Close()
		return nil, err
	}
	if err := os.MkdirAll(lease.path, 0700); err != nil {
		lease.Close()
		return nil, err
	}
	return lease, nil
}

func (l *Lease) Path() string { return l.path }
func (l *Lease) Dir() string  { return filepath.Dir(l.path) }
func (l *Lease) Close() error {
	if l.lock == nil {
		return nil
	}
	err := l.lock.Close()
	l.lock = nil
	return err
}
