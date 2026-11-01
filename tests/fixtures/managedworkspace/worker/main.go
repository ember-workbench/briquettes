// The proof worker executes an ordinary Temporal activity against its own local
// filesystem. File transfer happens in a different container over rsync/SSH.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/ember-workbench/briquettes/pkg/process"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/ember-workbench/briquettes/internal/agent/sessions"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/harness"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	temporalworker "go.temporal.io/sdk/worker"

	"github.com/ember-workbench/briquettes/internal/logging"
	workerhost "github.com/ember-workbench/briquettes/internal/worker"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
	"github.com/ember-workbench/briquettes/internal/workspace"
	"github.com/ember-workbench/briquettes/tests/fixtures/managedworkspace"
)

const proofHeartbeatInterval = 100 * time.Millisecond

func main() {
	logging.Configure(os.Stdout, "workspace-proof")
	if err := run(); err != nil {
		slog.Error("workspace proof worker failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	root, queue, id := os.Getenv(workspace.EnvRoot), os.Getenv(managedworkspace.EnvQueue), os.Getenv(managedworkspace.EnvIdentity)
	if root == "" || queue == "" || id == "" {
		return errors.New("workspace proof requires root, queue and identity")
	}
	files, err := workspace.New(root, managedworkspace.Group)
	if err != nil {
		return err
	}
	connection, err := client.Dial(client.Options{HostPort: os.Getenv(managedworkspace.EnvTemporal), Namespace: os.Getenv(managedworkspace.EnvNamespace)})
	if err != nil {
		return err
	}
	defer connection.Close()
	business := func(ctx context.Context, input managedworkspace.Input) (managedworkspace.Output, error) {
		lease, err := files.Acquire(ctx, input.Workspace)
		if err != nil {
			return managedworkspace.Output{}, err
		}
		defer func(close func() error) { _ = close() }(lease.Close) // Best-effort cleanup.

		if input.Expected != "" {
			data, err := os.ReadFile(filepath.Join(lease.Path(), managedworkspace.ContentFile))
			if err != nil {
				return managedworkspace.Output{}, err
			}
			if string(data) != input.Expected && string(data) != input.Value {
				return managedworkspace.Output{}, fmt.Errorf("restored content differs from expected state")
			}
		}
		attempt := int(activity.GetInfo(ctx).Attempt)
		trace, err := os.OpenFile(filepath.Join(lease.Path(), managedworkspace.AttemptFile), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			return managedworkspace.Output{}, err
		}
		_, writeErr := fmt.Fprintln(trace, strconv.Itoa(attempt))
		if err := errors.Join(writeErr, trace.Close()); err != nil {
			return managedworkspace.Output{}, err
		}
		if err := os.WriteFile(filepath.Join(lease.Path(), managedworkspace.ContentFile), []byte(input.Value), 0600); err != nil {
			return managedworkspace.Output{}, err
		}
		if input.Wait {
			heartbeat := time.NewTicker(proofHeartbeatInterval)
			defer heartbeat.Stop()
			for {
				activity.RecordHeartbeat(ctx, "workspace-written")
				select {
				case <-ctx.Done():
					return managedworkspace.Output{}, ctx.Err()
				case <-heartbeat.C:
				}
			}
		}
		if attempt <= input.FailAttempts {
			return managedworkspace.Output{}, errors.New("injected native activity failure")
		}
		var nativeID string
		if input.Runtime != nil {
			nativeID, err = runNativeConversation(ctx, lease, input)
			if err != nil {
				return managedworkspace.Output{}, err
			}
		}
		return managedworkspace.Output{Outcome: "completed", Host: id, Attempt: attempt, NativeID: nativeID}, nil
	}
	host, err := workerhost.New(connection, definition.WorkerDescriptor{ID: managedworkspace.WorkerID, Queue: queue, Revision: managedworkspace.WorkerRevision, WorkspaceGroup: managedworkspace.Group}, workerhost.Activity(managedworkspace.ActivityName, business))
	if err != nil {
		return err
	}
	if err := host.Start(); err != nil {
		return err
	}
	defer host.Stop()
	metadata := managedworkspace.Runtime{Target: workspaceflow.Target{ID: id, Queue: queue, Endpoint: os.Getenv(managedworkspace.EnvEndpoint), Generation: uuid.NewString()}}
	data, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(root, managedworkspace.RuntimeFile), data, 0600); err != nil {
		return err
	}

	sessionTarget := metadata.Target
	sessionTarget.Queue = managedworkspace.SharedQueue
	runtime := workspace.Runtime{Target: sessionTarget, WorkerID: managedworkspace.WorkerID, Revision: managedworkspace.WorkerRevision, Group: managedworkspace.Group}
	runtimeData, err := json.Marshal(runtime)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(root, workspace.RuntimeFile), runtimeData, 0600); err != nil {
		return err
	}

	sessionHost, err := workerhost.New(connection, definition.WorkerDescriptor{ID: managedworkspace.WorkerID, Queue: managedworkspace.SharedQueue, Revision: managedworkspace.WorkerRevision, WorkspaceGroup: managedworkspace.Group},
		workerhost.Activity(managedworkspace.ActivityName, business),
		workerhost.Activity(workspaceflow.DescribeActivity, func(context.Context, workspaceflow.DescribeInput) (workspaceflow.Target, error) {
			return sessionTarget, nil
		}))
	if err != nil {
		return err
	}
	if err := sessionHost.Start(); err != nil {
		return err
	}
	defer sessionHost.Stop()
	<-temporalworker.InterruptCh()
	return nil
}

// Exercise the pinned CLIs against a synthetic provider. This is fixture-only;
// production agent invocation and conversation handling remain unchanged.
func runNativeConversation(ctx context.Context, lease *workspace.Lease, input managedworkspace.Input) (string, error) {
	if input.Runtime.Harness == harness.BackendCodex {
		if _, err := os.Stat(filepath.Join(lease.Path(), ".git")); os.IsNotExist(err) {
			command := exec.CommandContext(ctx, "git", "init", lease.Path())
			command.Stdout, command.Stderr = os.Stdout, os.Stderr
			if err := process.Run(ctx, command); err != nil {
				return "", err
			}
		}
	}
	identity, err := artifact.InputDigest(input.Runtime)
	if err != nil {
		return "", err
	}
	conversation, err := sessions.Open(ctx, filepath.Join(lease.Dir(), "conversations", "native"), identity, input.Visit == 1)
	if err != nil {
		return "", err
	}
	briquettes, err := harness.New(harness.Config{})
	if err != nil {
		return "", err
	}
	_, err = briquettes.Run(ctx, harness.Request{Runtime: input.Runtime, Repo: lease.Path(), SessionDir: conversation.Home(), Prompt: input.Value, Stdout: os.Stdout, Stderr: os.Stderr, ResumeID: conversation.NativeID(), NativeSession: func(id string) error { return conversation.RecordNativeID(ctx, id) }})
	return conversation.NativeID(), err
}
