// Package workspacemanager owns execution directory transfers, not business execution.
package workspacemanager

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"

	"go.temporal.io/sdk/temporal"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/capture"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
	"github.com/ember-workbench/briquettes/internal/workspace"
	"github.com/ember-workbench/briquettes/pkg/rsync"
)

const (
	CopiesDirectory      = "copies"
	DefaultSSHPort       = "2222"
	defaultSSHUser       = "worker"
	runtimeSizeLimit     = 16 << 10
	privateDirectoryMode = 0700
	// Native CLI credentials are regenerated from worker environment on invocation.
	// These filters exclude only managed native homes, preserving project files.
	retainedCredentialFilter = "/workspaces/*/conversations/**/.claude/mcp.json"
	freshCredentialFilter    = "/workspaces/*/.invoke-*/**/.claude/mcp.json"
)

var endpointPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]*$`)

type Config struct {
	Root     string
	Transfer rsync.Client
}
type Manager struct {
	root     string
	transfer rsync.Client
}

func New(config Config) (*Manager, error) {
	if config.Root == "" || config.Transfer.KeyFile == "" || config.Transfer.KnownHosts == "" {
		return nil, fmt.Errorf("manager requires storage and SSH credentials")
	}
	if config.Transfer.User == "" {
		config.Transfer.User = defaultSSHUser
	}
	if config.Transfer.Port == "" {
		config.Transfer.Port = DefaultSSHPort
	}
	root, err := filepath.Abs(config.Root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(root, privateDirectoryMode); err != nil {
		return nil, err
	}
	return &Manager{root: root, transfer: config.Transfer}, nil
}

// CopyPath validates every path component before selecting a manager-owned copy.
func (m *Manager) CopyPath(ref workspaceflow.CopyRef) (string, error) {
	group, err := workspace.ExecutionDirectory(m.root, ref.ExecutionID, ref.Group)
	if err != nil {
		return "", err
	}
	if !steps.ValidID(ref.RunID) || !steps.ValidID(ref.StepID) || ref.Visit < 1 {
		return "", fmt.Errorf("invalid saved workspace reference")
	}
	key, err := artifact.InputDigest(ref)
	if err != nil {
		return "", err
	}
	return filepath.Join(group, CopiesDirectory, key), nil
}

func remoteDirectory(executionID, group string) (string, error) {
	path, err := workspace.ExecutionDirectory("", executionID, group)
	if err != nil {
		return "", err
	}
	return filepath.ToSlash(path) + "/", nil
}

func (m *Manager) runtime(ctx context.Context, target workspaceflow.Target) (workspace.Runtime, error) {
	var runtime workspace.Runtime
	if err := validateTarget(target); err != nil {
		return runtime, invalidWorkspace(err)
	}
	directory, err := os.MkdirTemp(m.root, ".runtime-")
	if err != nil {
		return runtime, err
	}
	defer func(path string) { _ = os.RemoveAll(path) }(directory) // Best-effort temporary-file cleanup.
	if err := m.transfer.Sync(ctx, target.Endpoint, workspace.RuntimeFile, directory+"/", false); err != nil {
		return runtime, err
	}
	file, err := os.Open(filepath.Join(directory, workspace.RuntimeFile))
	if err != nil {
		return runtime, err
	}
	defer func(close func() error) { _ = close() }(file.Close) // Best-effort cleanup.
	data, err := io.ReadAll(io.LimitReader(file, runtimeSizeLimit+1))
	if err != nil {
		return runtime, err
	}
	if len(data) > runtimeSizeLimit {
		return runtime, fmt.Errorf("worker runtime exceeds size limit")
	}
	if err := steps.Decode(data, &runtime); err != nil {
		return runtime, err
	}
	if runtime.Target != target || !steps.ValidID(runtime.WorkerID) || !steps.ValidID(runtime.Group) || runtime.Revision == "" {
		return runtime, workerUnavailable("worker runtime does not match the session-assigned target")
	}

	return runtime, nil
}

func validateTarget(target workspaceflow.Target) error {
	if !steps.ValidID(target.ID) || target.Queue == "" || !steps.ValidID(target.Generation) || !endpointPattern.MatchString(target.Endpoint) {
		return fmt.Errorf("invalid session-assigned workspace target")
	}
	return nil
}

func (m *Manager) Setup(ctx context.Context, input workspaceflow.SetupInput) (workspaceflow.Target, error) {
	stop := heartbeat(ctx)
	defer stop()
	ctx = managerScope(ctx, input.Invocation, input.Group, input.Target)
	var zero workspaceflow.Target
	remote, err := remoteDirectory(input.Invocation.ExecutionID, input.Group)
	if err != nil {
		return zero, invalidWorkspace(err)
	}
	for _, name := range input.Names {
		if !steps.ValidID(name) {
			return zero, invalidWorkspace(fmt.Errorf("invalid named workspace"))
		}
	}
	lock, err := workspace.AcquireStateRead(ctx, m.root)
	if err != nil {
		return zero, err
	}
	defer func(close func() error) { _ = close() }(lock.Close) // Best-effort cleanup.
	source, err := m.setupSource(ctx, input)
	if err != nil {
		return zero, err
	}
	runtime, err := m.runtime(ctx, input.Target)
	if err != nil {
		return zero, err
	}
	if runtime.WorkerID != input.Invocation.WorkerID || runtime.Group != input.Group || runtime.Revision != input.Invocation.WorkerRevision {
		return zero, invalidWorkspace(fmt.Errorf("worker runtime does not match invocation"))
	}
	if source == "" {
		source, err = os.MkdirTemp(m.root, ".empty-")
		if err != nil {
			return zero, err
		}
		defer func(path string) { _ = os.RemoveAll(path) }(source) // Best-effort temporary-file cleanup.
	}
	if err := m.transfer.Sync(ctx, input.Target.Endpoint, source+"/", remote, true); err != nil {
		return zero, err
	}
	return runtime.Target, nil
}

func (m *Manager) Save(ctx context.Context, input workspaceflow.SaveInput) (workspaceflow.CopyRef, error) {
	stop := heartbeat(ctx)
	defer stop()
	ctx = managerScope(ctx, input.Invocation, input.Group, input.Target)
	return m.save(ctx, input)
}

func (m *Manager) Cleanup(ctx context.Context, input workspaceflow.CleanupInput) error {
	stop := heartbeat(ctx)
	defer stop()
	ctx = managerScope(ctx, steps.Invocation{ExecutionID: input.Saved.ExecutionID, StepID: input.Saved.StepID, Visit: input.Saved.Visit}, input.Saved.Group, input.Target)
	lock, err := workspace.AcquireStateRead(ctx, m.root)
	if err != nil {
		return err
	}
	defer func(close func() error) { _ = close() }(lock.Close) // Best-effort cleanup.
	current, found, err := m.readCurrent(ctx, input.Saved.ExecutionID, input.Saved.Group)
	if err != nil {
		return err
	}
	if !found || current != input.Saved {
		return invalidWorkspace(fmt.Errorf("cleanup Save is missing or superseded"))
	}
	runtime, err := m.runtime(ctx, input.Target)
	if err != nil {
		return err
	}
	if runtime.Group != input.Saved.Group {
		return workerUnavailable("worker workspace group changed; preserve source workspace")
	}
	destination, err := remoteDirectory(input.Saved.ExecutionID, input.Saved.Group)
	if err != nil {
		return err
	}
	empty, err := os.MkdirTemp(m.root, ".empty-")
	if err != nil {
		return err
	}
	defer func(path string) { _ = os.RemoveAll(path) }(empty) // Best-effort temporary-file cleanup.
	// Keep pending publication available to the worker's existing sender. It is
	// also in the saved copy; API ingestion already deduplicates original IDs.
	return m.transfer.Sync(ctx, input.Target.Endpoint, empty+"/", destination, true, capture.DefaultOutboxDirectory)
}

func managerScope(ctx context.Context, inv steps.Invocation, group string, target workspaceflow.Target) context.Context {
	return logging.NewContext(ctx, slog.String(logging.ExecutionID, inv.ExecutionID), slog.String(logging.StepID, inv.StepID), slog.Int(logging.Visit, inv.Visit), slog.String(logging.WorkerID, inv.WorkerID), slog.String("workspace_group", group), slog.String("worker_instance", target.ID))
}

func invalidWorkspace(err error) error {
	return temporal.NewNonRetryableApplicationError(err.Error(), workspaceflow.InvalidWorkspaceErrorType, err)
}

func workerUnavailable(message string) error {
	return temporal.NewNonRetryableApplicationError(message, workspaceflow.WorkerUnavailableErrorType, nil)
}
