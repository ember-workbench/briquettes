package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/uuid"

	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

const (
	envWorkerInstance    = "WORKER_INSTANCE_ID"
	envWorkspaceEndpoint = "WORKSPACE_ENDPOINT"
	runtimeFilePattern   = ".worker-*"
)

func initializeRuntime(ctx context.Context, c *configuration) error {
	if c.Workspaces == nil {
		return nil
	}
	id := os.Getenv(envWorkerInstance)
	if id == "" {
		hostname, err := os.Hostname()
		if err != nil {
			return err
		}
		id = hostname
	}
	endpoint := os.Getenv(envWorkspaceEndpoint)
	if endpoint == "" {
		return fmt.Errorf("%s is required for workspace workers", envWorkspaceEndpoint)
	}
	runtime := workspace.Runtime{WorkerID: c.Descriptor.ID, Revision: c.Descriptor.Revision, Group: c.Descriptor.WorkspaceGroup, Target: workspace.Target{ID: id, Queue: c.Descriptor.Queue, Endpoint: endpoint, Generation: uuid.NewString()}}
	lock, err := workspace.AcquireStateWrite(ctx, c.Workspaces.Root())
	if err != nil {
		return err
	}
	defer func(close func() error) { _ = close() }(lock.Close) // Best-effort cleanup.
	data, err := json.Marshal(runtime)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(c.Workspaces.Root(), runtimeFilePattern)
	if err != nil {
		return err
	}
	defer func(path string) { _ = os.Remove(path) }(file.Name()) // Best-effort temporary-file cleanup.
	if _, err := file.Write(data); err != nil {
		_ = file.Close() // Best-effort cleanup after an earlier failure.
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close() // Best-effort cleanup after an earlier failure.
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), filepath.Join(c.Workspaces.Root(), workspace.RuntimeFile)); err != nil {
		return err
	}
	c.Runtime = &runtime
	return nil
}

func (c configuration) describeWorkspaceWorker(_ context.Context, _ workspaceflow.DescribeInput) (workspaceflow.Target, error) {
	if c.Runtime == nil {
		return workspaceflow.Target{}, fmt.Errorf("workspace worker runtime is unavailable")
	}
	return c.Runtime.Target, nil
}
