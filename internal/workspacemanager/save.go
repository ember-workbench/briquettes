package workspacemanager

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

func (m *Manager) save(ctx context.Context, input workspaceflow.SaveInput) (workspaceflow.CopyRef, error) {
	ref := workspaceflow.CopyRef{ExecutionID: input.Invocation.ExecutionID, Group: input.Group, RunID: input.RunID, StepID: input.Invocation.StepID, Visit: input.Invocation.Visit}
	destination, err := m.CopyPath(ref)
	if err != nil {
		return ref, invalidWorkspace(err)
	}
	if err := validateTarget(input.Target); err != nil {
		return ref, invalidWorkspace(err)
	}
	lock, err := workspace.AcquireStateWrite(ctx, m.root)
	if err != nil {
		return ref, err
	}
	defer func(close func() error) { _ = close() }(lock.Close) // Best-effort cleanup.
	if err := m.checkPath(destination); err != nil {
		return ref, err
	}
	current, hasCurrent, err := m.readCurrent(ctx, ref.ExecutionID, ref.Group)
	if err != nil {
		return ref, err
	}
	receiptPath, err := m.operationPath(ref)
	if err != nil {
		return ref, err
	}
	// A replacement session may acknowledge a completed Save from another
	// physical worker. Invocation, result and failure status remain immutable;
	// the session-assigned transfer endpoint is not logical input identity.
	logicalInput := input
	logicalInput.Target = workspaceflow.Target{}
	digest, err := artifact.InputDigest(logicalInput)
	if err != nil {
		return ref, err
	}
	var record saveRecord
	found, err := m.readMetadata(ctx, receiptPath, &record)
	if err != nil {
		return ref, err
	}
	if found && (record.Ref != ref || (record.Ready && record.Digest != digest)) {
		return ref, invalidWorkspace(fmt.Errorf("saved invocation has different identity or inputs"))
	}
	if hasCurrent && current == ref {
		if !found || !record.Ready {
			return ref, invalidWorkspace(fmt.Errorf("published workspace has no completed Save receipt"))
		}
		m.retireAfterSave(ctx, ref)
		return ref, nil
	}
	if found {
		if (record.Basis == nil && hasCurrent) || (record.Basis != nil && (!hasCurrent || *record.Basis != current)) {
			return ref, invalidWorkspace(fmt.Errorf("Save was superseded by another published workspace"))
		}
		// Recovery may run the same graph visit on a replacement worker after
		// collection failed. Only an incomplete receipt may adopt its new inputs;
		// the basis fence above prevents an older attempt rewinding current.
		if record.Digest != digest {
			record.Digest = digest
			if err := m.writeMetadata(ctx, receiptPath, record); err != nil {
				return ref, err
			}
		}
	} else {
		record = saveRecord{Ref: ref, Digest: digest}
		if hasCurrent {
			record.Basis = &current
		}
		if err := m.writeMetadata(ctx, receiptPath, record); err != nil {
			return ref, err
		}
	}
	staging, err := m.stagingPath(ref)
	if err != nil {
		return ref, err
	}
	if !record.Ready {
		if _, err := os.Lstat(destination); err == nil {
			return ref, invalidWorkspace(fmt.Errorf("unpublished workspace has no completed Save receipt"))
		} else if !os.IsNotExist(err) {
			return ref, err
		}
		if err := m.collect(ctx, input, current, hasCurrent, staging); err != nil {
			return ref, err
		}
		record.Ready = true
		if err := m.writeMetadata(ctx, receiptPath, record); err != nil {
			return ref, err
		}
	}
	if info, err := os.Stat(destination); os.IsNotExist(err) {
		if err := os.MkdirAll(filepath.Dir(destination), privateDirectoryMode); err != nil {
			return ref, err
		}
		if err := os.Rename(staging, destination); err != nil {
			return ref, fmt.Errorf("finalize workspace collection: %w", err)
		}
		if err := syncDirectory(filepath.Dir(destination)); err != nil {
			return ref, err
		}
	} else if err != nil {
		return ref, err
	} else if !info.IsDir() {
		return ref, invalidWorkspace(fmt.Errorf("completed workspace is not a directory"))
	}
	if err := m.publishCurrent(ctx, ref); err != nil {
		return ref, err
	}
	m.retireAfterSave(ctx, ref)
	return ref, nil
}

func (m *Manager) collect(ctx context.Context, input workspaceflow.SaveInput, current workspaceflow.CopyRef, hasCurrent bool, staging string) error {
	runtime, err := m.runtime(ctx, input.Target)
	if err != nil {
		return err
	}
	if !matchesInvocation(runtime, input) {
		return invalidWorkspace(fmt.Errorf("worker runtime does not match invocation"))
	}
	source, err := remoteDirectory(input.Invocation.ExecutionID, input.Group)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(staging); err != nil {
		return err
	}
	if err := os.MkdirAll(staging, privateDirectoryMode); err != nil {
		return err
	}
	basis := ""
	if hasCurrent {
		basis, err = m.CopyPath(current)
		if err != nil {
			return err
		}
	}
	if err := m.transfer.SyncWithBasis(ctx, input.Target.Endpoint, source, staging+"/", basis, retainedCredentialFilter, freshCredentialFilter); err != nil {
		return err
	}
	runtime, err = m.runtime(ctx, input.Target)
	if err != nil {
		return err
	}
	if !matchesInvocation(runtime, input) {
		return workerUnavailable("worker lifetime changed during collection")
	}
	return syncDirectory(staging)
}

func matchesInvocation(runtime workspace.Runtime, input workspaceflow.SaveInput) bool {
	return runtime.Target == input.Target && runtime.WorkerID == input.Invocation.WorkerID && runtime.Group == input.Group && runtime.Revision == input.Invocation.WorkerRevision
}

func (m *Manager) retireAfterSave(ctx context.Context, ref workspaceflow.CopyRef) {
	if err := m.retire(ctx, ref); err != nil {
		slog.WarnContext(ctx, "superseded workspace retirement deferred", "saved", ref, "error", err)
	}
}
