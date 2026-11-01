package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
)

// Manager owns one workflow-assigned workspace storage root. It never infers
// identity from a pod name or deletes a workspace during an activity retry.
type Manager struct{ root, group string }

// Lease holds the workspace’s OS file lock. Callers must finish or stop writable
// subprocesses before closing it, so a retry cannot overlap an old writer.
type Lease struct {
	path  string
	lock  *os.File
	state *os.File
}

// New binds a storage root to one factory-defined workspace group. The caller must
// provide durable storage and enforce its access/fencing across worker instances.
func New(root, group string) (*Manager, error) {
	if !stepcontract.ValidID(group) {
		return nil, fmt.Errorf("invalid workspace group")
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absolute, 0700); err != nil {
		return nil, err
	}
	return &Manager{root: absolute, group: group}, nil
}

// Root returns the local execution storage root.
func (m *Manager) Root() string { return m.root }

// Group returns the worker workspace group configured for this manager.
func (m *Manager) Group() string { return m.group }

// Acquire waits for exclusive access and verifies the saved workspace identity.
// Existing files are retained; an established but missing checkout is an error,
// not permission to silently recreate lost work.
func (m *Manager) Acquire(ctx context.Context, id ID) (*Lease, error) {
	if !stepcontract.ValidID(id.ExecutionID) || id.Group != m.group || !stepcontract.ValidID(id.Name) {
		return nil, fmt.Errorf("workspace identity does not match worker group")
	}
	state, err := AcquireStateRead(ctx, m.root)
	if err != nil {
		return nil, err
	}
	acquired := false
	defer func() {
		if !acquired {
			_ = state.Close() // Best-effort cleanup after an earlier failure.
		}
	}()
	dir := workspaceDirectory(m.root, id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock, err := acquireLock(ctx, filepath.Join(dir, LockFile))
	if err != nil {
		return nil, err
	}
	lease := &Lease{path: filepath.Join(dir, WorkspaceDirectory), lock: lock, state: state}
	marker := filepath.Join(dir, IdentityFile)
	data, err := os.ReadFile(marker)
	if os.IsNotExist(err) {
		entries, readErr := os.ReadDir(dir)
		if readErr != nil {
			_ = lease.Close() // Best-effort cleanup after an earlier failure.
			return nil, readErr
		}
		for _, entry := range entries {
			if entry.Name() != LockFile {
				_ = lease.Close() // Best-effort cleanup after an earlier failure.
				return nil, fmt.Errorf("established workspace identity is unavailable")
			}
		}
		data, _ = json.Marshal(id)
		file, createErr := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if createErr != nil {
			_ = lease.Close() // Best-effort cleanup after an earlier failure.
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
		var saved ID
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
		_ = lease.Close() // Best-effort cleanup after an earlier failure.
		return nil, err
	}
	if err := os.MkdirAll(lease.path, 0700); err != nil {
		_ = lease.Close() // Best-effort cleanup after an earlier failure.
		return nil, err
	}
	acquired = true
	return lease, nil
}

// Path returns the leased repository/work directory.
func (l *Lease) Path() string { return l.path }

// Dir returns the workspace directory containing the workspace and recovery metadata.
func (l *Lease) Dir() string { return filepath.Dir(l.path) }

// Close releases the exclusive workspace lease; callers must first stop all writers.
func (l *Lease) Close() error {
	if l.lock == nil {
		return nil
	}
	err := errors.Join(l.lock.Close(), l.state.Close())
	l.lock = nil
	return err
}
