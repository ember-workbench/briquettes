package workspacemanager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

const (
	currentFile        = "current.json"
	saveRecordsDir     = "saves"
	stagingDir         = ".staging"
	metadataLimit      = 16 << 10
	metadataExtension  = ".json"
	metadataTempPrefix = ".metadata-"
)

// saveRecord is kept after payload retirement to fence retries of older Saves.
// Ready means collection and target validation completed, not that current was
// published. This lets a lost response/restart finish without the source worker.
type saveRecord struct {
	Ref    workspaceflow.CopyRef  `json:"ref"`
	Basis  *workspaceflow.CopyRef `json:"basis,omitempty"`
	Digest string                 `json:"input_digest"`
	Ready  bool                   `json:"ready"`
}

func (m *Manager) groupPath(executionID, group string) (string, error) {
	path, err := workspace.ExecutionDirectory(m.root, executionID, group)
	if err != nil {
		return "", invalidWorkspace(err)
	}
	if err := m.checkPath(path); err != nil {
		return "", err
	}
	return path, nil
}

// checkPath rejects symlinked manager-owned paths. Agent-created symlinks inside
// a transferred tree remain ordinary payload and are never traversed for control
// metadata or generation deletion. Callers hold the manager's root state lock.
func (m *Manager) checkPath(path string) error {
	rel, err := filepath.Rel(m.root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return invalidWorkspace(fmt.Errorf("workspace path escapes manager root"))
	}
	for path != m.root {
		info, err := os.Lstat(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("inspect manager path: %w", err)
		}
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return invalidWorkspace(fmt.Errorf("symlinked manager path: %s", path))
		}
		path = filepath.Dir(path)
	}
	return nil
}

func (m *Manager) readMetadata(ctx context.Context, path string, out any) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := m.checkPath(path); err != nil {
		return false, err
	}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("open workspace metadata: %w", err)
	}
	data, err := io.ReadAll(io.LimitReader(file, metadataLimit+1))
	err = errors.Join(err, file.Close())
	if err != nil {
		return false, fmt.Errorf("read workspace metadata: %w", err)
	}
	if len(data) > metadataLimit {
		return false, invalidWorkspace(fmt.Errorf("workspace metadata exceeds size limit"))
	}
	if err := json.Unmarshal(data, out); err != nil {
		return false, invalidWorkspace(fmt.Errorf("decode workspace metadata: %w", err))
	}
	return true, nil
}

func (m *Manager) writeMetadata(ctx context.Context, path string, value any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := m.checkPath(path); err != nil {
		return err
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, privateDirectoryMode); err != nil {
		return fmt.Errorf("create metadata directory: %w", err)
	}
	file, err := os.CreateTemp(dir, metadataTempPrefix)
	if err != nil {
		return err
	}
	defer func(path string) { _ = os.Remove(path) }(file.Name()) // Best-effort temporary-file cleanup.
	_, writeErr := file.Write(data)
	syncErr := file.Sync()
	err = errors.Join(writeErr, syncErr, file.Close())
	if err != nil {
		return fmt.Errorf("write workspace metadata: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return fmt.Errorf("publish workspace metadata: %w", err)
	}
	return syncDirectory(dir)
}

func syncDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(directory.Sync(), directory.Close())
}

func (m *Manager) readCurrent(ctx context.Context, executionID, group string) (workspaceflow.CopyRef, bool, error) {
	var ref workspaceflow.CopyRef
	dir, err := m.groupPath(executionID, group)
	if err != nil {
		return ref, false, err
	}
	found, err := m.readMetadata(ctx, filepath.Join(dir, currentFile), &ref)
	if err != nil || !found {
		return ref, found, err
	}
	if ref.ExecutionID != executionID || ref.Group != group {
		return ref, false, invalidWorkspace(fmt.Errorf("current workspace identity mismatch"))
	}
	if err := m.requireCopy(ref); err != nil {
		return ref, false, err
	}
	return ref, true, nil
}

func (m *Manager) setupSource(ctx context.Context, input workspaceflow.SetupInput) (string, error) {
	if input.Source != nil {
		if input.Source.ExecutionID != input.Invocation.ExecutionID || input.Source.Group != input.Group {
			return "", invalidWorkspace(fmt.Errorf("saved workspace belongs to another execution/group"))
		}
		if _, err := m.CopyPath(*input.Source); err != nil {
			return "", invalidWorkspace(err)
		}
	}
	current, found, err := m.readCurrent(ctx, input.Invocation.ExecutionID, input.Group)
	if err != nil {
		return "", err
	}
	if !found {
		if input.Source != nil {
			return "", invalidWorkspace(fmt.Errorf("established current workspace is unavailable"))
		}
		return "", nil
	}
	return m.CopyPath(current)
}

func (m *Manager) requireCopy(ref workspaceflow.CopyRef) error {
	path, err := m.CopyPath(ref)
	if err != nil {
		return invalidWorkspace(err)
	}
	if err := m.checkPath(path); err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("saved workspace unavailable: %w", err)
	}
	if !info.IsDir() {
		return invalidWorkspace(fmt.Errorf("saved workspace is not a directory"))
	}
	return nil
}

func (m *Manager) publishCurrent(ctx context.Context, ref workspaceflow.CopyRef) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := m.requireCopy(ref); err != nil {
		return err
	}
	dir, err := m.groupPath(ref.ExecutionID, ref.Group)
	if err != nil {
		return err
	}
	return m.writeMetadata(ctx, filepath.Join(dir, currentFile), ref)
}

func (m *Manager) generationMetadataPath(ref workspaceflow.CopyRef, directory, suffix string) (string, error) {
	if _, err := m.CopyPath(ref); err != nil {
		return "", invalidWorkspace(err)
	}
	group, err := m.groupPath(ref.ExecutionID, ref.Group)
	if err != nil {
		return "", err
	}
	key, err := artifact.InputDigest(ref)
	if err != nil {
		return "", err
	}
	path := filepath.Join(group, directory, key+suffix)
	return path, m.checkPath(path)
}

func (m *Manager) operationPath(ref workspaceflow.CopyRef) (string, error) {
	return m.generationMetadataPath(ref, saveRecordsDir, metadataExtension)
}

func (m *Manager) stagingPath(ref workspaceflow.CopyRef) (string, error) {
	return m.generationMetadataPath(ref, stagingDir, "")
}

// retire removes generation payloads, retaining small operation receipts to
// fence stale retries. It never descends into agent-created payload symlinks.
func (m *Manager) retire(ctx context.Context, ref workspaceflow.CopyRef) error {
	current, found, err := m.readCurrent(ctx, ref.ExecutionID, ref.Group)
	if err != nil {
		return err
	}
	if !found || current != ref {
		return invalidWorkspace(fmt.Errorf("cannot retire against a superseded workspace"))
	}
	keep, err := m.CopyPath(ref)
	if err != nil {
		return err
	}
	group, err := m.groupPath(ref.ExecutionID, ref.Group)
	if err != nil {
		return err
	}
	if err := m.retireCandidates(ctx, filepath.Join(group, CopiesDirectory), ref, keep); err != nil {
		return err
	}
	return m.retireCandidates(ctx, filepath.Join(group, stagingDir), ref, "")
}

func (m *Manager) retireCandidates(ctx context.Context, directory string, current workspaceflow.CopyRef, keep string) error {
	if err := m.checkPath(directory); err != nil {
		return err
	}
	entries, err := os.ReadDir(directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		path := filepath.Join(directory, entry.Name())
		if err := m.checkPath(path); err != nil {
			return err
		}
		if path == keep {
			continue
		}
		pending, err := m.pendingReplacement(ctx, current, entry.Name())
		if err != nil {
			return err
		}
		if pending {
			continue
		}
		if !entry.IsDir() {
			return invalidWorkspace(fmt.Errorf("unexpected saved workspace entry: %s", path))
		}
		if err := os.RemoveAll(path); err != nil {
			return fmt.Errorf("retire saved workspace: %w", err)
		}
	}
	return nil
}

// An at-least-once retry of current must not remove a newer collection that is
// still based on current. It may have finished transfer but not publication.
func (m *Manager) pendingReplacement(ctx context.Context, current workspaceflow.CopyRef, key string) (bool, error) {
	group, err := m.groupPath(current.ExecutionID, current.Group)
	if err != nil {
		return false, err
	}
	var record saveRecord
	found, err := m.readMetadata(ctx, filepath.Join(group, saveRecordsDir, key+metadataExtension), &record)
	if err != nil || !found {
		return false, err
	}
	path, err := m.CopyPath(record.Ref)
	if err != nil || record.Ref.ExecutionID != current.ExecutionID || record.Ref.Group != current.Group || filepath.Base(path) != key {
		return false, invalidWorkspace(fmt.Errorf("save receipt identity mismatch during retirement"))
	}
	return record.Ref != current && record.Basis != nil && *record.Basis == current, nil
}
