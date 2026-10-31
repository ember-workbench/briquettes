package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	workflowservice "go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	temporalworker "go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
	"github.com/ember-workbench/briquettes/internal/workspace"
	"github.com/ember-workbench/briquettes/pkg/process"
	"github.com/ember-workbench/briquettes/tests/fixtures/managedworkspace"
)

const (
	managedProofWorkflowName = "ManagedWorkspaceLifecycleProof"
	managedProofTimeout      = time.Minute
	managedProofTaskTimeout  = 5 * time.Second
	managedProofLostTimeout  = 10 * time.Second
	managedProofRetry        = 100 * time.Millisecond
	managedProofSSHTimeout   = "2"
	managedProofInvalidPort  = "1"
	managedProofLargeFile    = "payload.bin"
	managedProofPayloadSize  = 256 << 10
	managedProofFilePoll     = 10 * time.Millisecond
)

type managedProofInput struct {
	Request       workspaceflow.Request
	Value         string
	FailAttempts  int
	QueueOverride string
	Wait          bool
	SecondStep    bool
}

func managedProofWorkflow(ctx workflow.Context, input managedProofInput) (workspaceflow.Result, error) {
	first, err := managedProofStep(ctx, input)
	if err != nil || !input.SecondStep {
		return first, err
	}
	input.Request.Setup.Source = &first.Saved
	input.Request.Setup.Invocation.Visit++
	input.Request.ActivityID = steps.ActivityID(input.Request.Setup.Invocation, "1")
	input.Value = "second"
	return managedProofStep(ctx, input)
}

func managedProofStep(ctx workflow.Context, input managedProofInput) (workspaceflow.Result, error) {
	return workspaceflow.Execute(ctx, input.Request, func(ctx workflow.Context, target workspaceflow.Target) (steps.Result, error) {
		queue := target.Queue
		if input.QueueOverride != "" {
			queue = input.QueueOverride
		}
		timeout := managedProofTaskTimeout
		if input.Wait {
			timeout = managedProofLostTimeout
		}
		ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
			TaskQueue:              queue,
			StartToCloseTimeout:    timeout,
			ScheduleToCloseTimeout: timeout,
			RetryPolicy:            &temporal.RetryPolicy{MaximumAttempts: 2, InitialInterval: managedProofRetry},
			WaitForCancellation:    true,
		})
		inv := input.Request.Setup.Invocation
		call := managedworkspace.Input{
			Invocation:   inv,
			Workspace:    workspace.For(inv, managedworkspace.Group, managedworkspace.Name),
			Value:        input.Value,
			FailAttempts: input.FailAttempts,
			Wait:         input.Wait,
		}
		var output managedworkspace.Output
		err := workflow.ExecuteActivity(ctx, managedworkspace.ActivityName, call).Get(ctx, &output)
		host, _ := json.Marshal(output.Host)
		return steps.Result{Outcome: output.Outcome, Exports: map[string]json.RawMessage{"host": host}}, err
	})
}

// This manager is a real Temporal worker with real rsync/SSH side effects.
// Selection is fixed by each test; it does not introduce a pool scheduler.
type managedProofManager struct {
	root               string
	seed               string
	endpoint           string
	failSaveOnce       bool
	interruptSaveOnce  bool
	partialInterrupted atomic.Bool
	rejectSaves        atomic.Bool
	rejectSaveVisit    atomic.Int32
	saveCalls          atomic.Int32
	cleanupCalls       atomic.Int32
}

func (m *managedProofManager) copyPath(ref workspaceflow.CopyRef) string {
	return filepath.Join(m.root, ref.ExecutionID, ref.Group, "copies", ref.RunID, ref.StepID, strconv.Itoa(ref.Visit))
}

func managedProofRemote(inv steps.Invocation, group string) string {
	return filepath.ToSlash(filepath.Join("executions", inv.ExecutionID, group)) + "/"
}

func (m *managedProofManager) target(ctx context.Context) (workspaceflow.Target, error) {
	dir, err := os.MkdirTemp(m.root, ".target-")
	if err != nil {
		return workspaceflow.Target{}, err
	}
	defer os.RemoveAll(dir)
	if err := managedProofRsync(ctx, m.endpoint, managedworkspace.SSHPort, managedworkspace.RuntimeFile, dir+"/", false); err != nil {
		return workspaceflow.Target{}, err
	}
	data, err := os.ReadFile(filepath.Join(dir, managedworkspace.RuntimeFile))
	if err != nil {
		return workspaceflow.Target{}, err
	}
	var runtime managedworkspace.Runtime
	if err := json.Unmarshal(data, &runtime); err != nil {
		return workspaceflow.Target{}, err
	}
	return runtime.Target, nil
}

func (m *managedProofManager) setup(ctx context.Context, input workspaceflow.SetupInput) (workspaceflow.Target, error) {
	target, err := m.target(ctx)
	if err != nil {
		return target, err
	}
	source := m.seed
	if input.Source != nil {
		source = m.copyPath(*input.Source)
	}
	err = managedProofRsync(ctx, target.Endpoint, managedworkspace.SSHPort, source+"/", managedProofRemote(input.Invocation, input.Group), true)
	return target, err
}

func (m *managedProofManager) save(ctx context.Context, input workspaceflow.SaveInput) (workspaceflow.CopyRef, error) {
	call := m.saveCalls.Add(1)
	ref := workspaceflow.CopyRef{ExecutionID: input.Invocation.ExecutionID, Group: input.Group, RunID: input.RunID, StepID: input.Invocation.StepID, Visit: input.Invocation.Visit}
	destination := m.copyPath(ref)
	if err := os.MkdirAll(destination, 0700); err != nil {
		return ref, err
	}
	port := managedworkspace.SSHPort
	rejectVisit := m.rejectSaveVisit.Load()
	if (m.failSaveOnce && call == 1) || m.rejectSaves.Load() || (rejectVisit > 0 && input.Invocation.Visit >= int(rejectVisit)) {
		port = managedProofInvalidPort
	}
	if m.interruptSaveOnce && call == 1 {
		return ref, m.interruptCopy(ctx, input.Target.Endpoint, managedProofRemote(input.Invocation, input.Group), destination)
	}
	err := managedProofRsync(ctx, input.Target.Endpoint, port, managedProofRemote(input.Invocation, input.Group), destination+"/", false)
	return ref, err
}

func (m *managedProofManager) cleanup(ctx context.Context, input workspaceflow.CleanupInput) error {
	m.cleanupCalls.Add(1)
	empty, err := os.MkdirTemp(m.root, ".empty-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(empty)
	inv := steps.Invocation{ExecutionID: input.Saved.ExecutionID}
	return managedProofRsync(ctx, input.Target.Endpoint, managedworkspace.SSHPort, empty+"/", managedProofRemote(inv, input.Saved.Group), true)
}

func managedProofRsync(ctx context.Context, endpoint, port, source, destination string, upload bool) error {
	command := managedProofRsyncCommand(ctx, endpoint, port, source, destination, upload)
	var output bytes.Buffer
	command.Stdout, command.Stderr = &output, &output
	if err := process.Run(ctx, command); err != nil {
		return fmt.Errorf("rsync workspace: %w: %s", err, output.String())
	}
	return nil
}

func managedProofRsyncCommand(ctx context.Context, endpoint, port, source, destination string, upload bool, extra ...string) *exec.Cmd {
	remote := "worker@" + endpoint + ":"
	if upload {
		destination = remote + destination
	} else {
		source = remote + source
	}
	ssh := strings.Join([]string{"ssh", "-i", managedworkspace.SSHClientKey, "-p", port,
		"-o", "UserKnownHostsFile=" + managedworkspace.SSHKnownHosts,
		"-o", "StrictHostKeyChecking=yes", "-o", "BatchMode=yes", "-o", "ConnectTimeout=" + managedProofSSHTimeout}, " ")
	args := append([]string{"-a", "--delete", "--mkpath", "-e", ssh}, extra...)
	args = append(args, "--", source, destination)
	return exec.CommandContext(ctx, "rsync", args...)
}

func (m *managedProofManager) interruptCopy(ctx context.Context, endpoint, source, destination string) error {
	transfer, cancel := context.WithCancel(ctx)
	defer cancel()
	command := managedProofRsyncCommand(transfer, endpoint, managedworkspace.SSHPort, source, destination+"/", false, "--bwlimit=1")
	done := make(chan error, 1)
	go func() { done <- process.Run(transfer, command) }()
	ticker := time.NewTicker(managedProofFilePoll)
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			return fmt.Errorf("slow rsync exited before fault injection: %w", err)
		case <-ctx.Done():
			cancel()
			<-done
			return ctx.Err()
		case <-ticker.C:
			dir := filepath.Join(destination, "workspaces", "working", "workspace")
			entries, _ := os.ReadDir(dir)
			for _, entry := range entries {
				if strings.HasPrefix(entry.Name(), "."+managedProofLargeFile+".") {
					cancel()
					<-done
					m.partialInterrupted.Store(true)
					// This injected transport failure is retryable; the activity's
					// own context was not canceled.
					return errors.New("injected interruption during rsync transfer")
				}
			}
		}
	}
}

type managedProofFixture struct {
	connection client.Client
	manager    *managedProofManager
	queue      string
	id         string
}

func newManagedProofFixture(t *testing.T, endpoint string) *managedProofFixture {
	t.Helper()
	if os.Getenv(managedworkspace.EnvEnabled) != "1" {
		t.Skip("requires isolated Temporal and workspace SSH proof services")
	}
	ctx, cancel := context.WithTimeout(context.Background(), managedProofTimeout)
	defer cancel()
	connection, err := client.DialContext(ctx, client.Options{HostPort: env("TEMPORAL_ADDRESS", "localhost:17233"), Namespace: env("TEMPORAL_NAMESPACE", "default")})
	require.NoError(t, err)
	t.Cleanup(connection.Close)
	id := fmt.Sprintf("managed-%d", time.Now().UnixNano())
	seedRoot := t.TempDir()
	files, err := workspace.New(seedRoot, managedworkspace.Group)
	require.NoError(t, err)
	inv := steps.Invocation{ExecutionID: id, StepID: "implement", Visit: 1, WorkerID: "development", WorkerRevision: "1", WorkflowDigest: "fixture"}
	lease, err := files.Acquire(ctx, workspace.For(inv, managedworkspace.Group, managedworkspace.Name))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(lease.Path(), managedworkspace.ContentFile), []byte("before"), 0600))
	require.NoError(t, lease.Close())
	m := &managedProofManager{root: t.TempDir(), seed: filepath.Join(seedRoot, "executions", id, managedworkspace.Group), endpoint: endpoint}
	queue := id + "-manager"
	host := temporalworker.New(connection, queue, temporalworker.Options{})
	host.RegisterWorkflowWithOptions(managedProofWorkflow, workflow.RegisterOptions{Name: managedProofWorkflowName})
	host.RegisterActivityWithOptions(m.setup, activity.RegisterOptions{Name: workspaceflow.SetupActivity})
	host.RegisterActivityWithOptions(m.save, activity.RegisterOptions{Name: workspaceflow.SaveActivity})
	host.RegisterActivityWithOptions(m.cleanup, activity.RegisterOptions{Name: workspaceflow.CleanupActivity})
	require.NoError(t, host.Start())
	t.Cleanup(host.Stop)
	return &managedProofFixture{connection: connection, manager: m, queue: queue, id: id}
}

func (f *managedProofFixture) input(visit int) managedProofInput {
	inv := steps.Invocation{ExecutionID: f.id, StepID: "implement", Visit: visit, WorkerID: "development", WorkerRevision: "1", WorkflowDigest: "fixture"}
	return managedProofInput{Value: "after", Request: workspaceflow.Request{
		Setup:          workspaceflow.SetupInput{Invocation: inv, Group: managedworkspace.Group, Names: []string{managedworkspace.Name}},
		ActivityID:     steps.ActivityID(inv, "1"),
		ManagerOptions: workflow.ActivityOptions{TaskQueue: f.queue, StartToCloseTimeout: managedProofTaskTimeout, ScheduleToCloseTimeout: managedProofTimeout, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 2, InitialInterval: managedProofRetry}},
	}}
}

func (f *managedProofFixture) run(t *testing.T, input managedProofInput) (workspaceflow.Result, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), managedProofTimeout)
	defer cancel()
	run, err := f.connection.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: fmt.Sprintf("%s-%d", f.id, input.Request.Setup.Invocation.Visit), TaskQueue: f.queue, WorkflowExecutionTimeout: managedProofTimeout}, managedProofWorkflowName, input)
	require.NoError(t, err)
	var result workspaceflow.Result
	err = run.Get(ctx, &result)
	if err != nil {
		result.Saved = workspaceflow.CopyRef{ExecutionID: f.id, Group: managedworkspace.Group, RunID: run.GetRunID(), StepID: "implement", Visit: input.Request.Setup.Invocation.Visit}
		if input.SecondStep {
			result.Saved.Visit++
		}
	}
	return result, err
}

func managedProofRead(t *testing.T, root, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "workspaces", "working", "workspace", name))
	require.NoError(t, err)
	return string(data)
}

func TestManagedWorkspaceTransfersBetweenNativeWorkers(t *testing.T) {
	f := newManagedProofFixture(t, managedworkspace.EndpointA)
	first, err := f.run(t, f.input(1))
	require.NoError(t, err)
	require.JSONEq(t, `"worker-a"`, string(first.Output.Exports["host"]))
	require.Equal(t, "after", managedProofRead(t, f.manager.copyPath(first.Saved), "content.txt"))
	f.manager.endpoint = managedworkspace.EndpointB
	secondInput := f.input(2)
	secondInput.Request.Setup.Source = &first.Saved
	secondInput.Value = "continued"
	second, err := f.run(t, secondInput)
	require.NoError(t, err)
	require.JSONEq(t, `"worker-b"`, string(second.Output.Exports["host"]))
	require.Equal(t, "continued", managedProofRead(t, f.manager.copyPath(second.Saved), "content.txt"))
	require.Equal(t, "1\n1\n", managedProofRead(t, f.manager.copyPath(second.Saved), "attempts.txt"))
	require.Equal(t, "after", managedProofRead(t, f.manager.copyPath(first.Saved), "content.txt"), "earlier copies must remain unchanged")
}

func TestManagedWorkspaceRsyncRetryDoesNotRerunBusiness(t *testing.T) {
	f := newManagedProofFixture(t, managedworkspace.EndpointA)
	f.manager.failSaveOnce = true
	result, err := f.run(t, f.input(1))
	require.NoError(t, err)
	require.Equal(t, int32(2), f.manager.saveCalls.Load())
	require.Equal(t, "1\n", managedProofRead(t, f.manager.copyPath(result.Saved), "attempts.txt"))
	require.Equal(t, int32(1), f.manager.cleanupCalls.Load())
}

func TestManagedWorkspaceCollectsExhaustedNativeFailure(t *testing.T) {
	f := newManagedProofFixture(t, managedworkspace.EndpointA)
	input := f.input(1)
	input.FailAttempts = 2
	result, err := f.run(t, input)
	require.ErrorContains(t, err, "injected native activity failure")
	require.Equal(t, "1\n2\n", managedProofRead(t, f.manager.copyPath(result.Saved), "attempts.txt"))
	require.Equal(t, "after", managedProofRead(t, f.manager.copyPath(result.Saved), "content.txt"))
	require.Equal(t, int32(1), f.manager.cleanupCalls.Load())
}

func TestManagedWorkspaceMissingQueueFailsWithinDeadline(t *testing.T) {
	f := newManagedProofFixture(t, managedworkspace.EndpointA)
	input := f.input(1)
	input.QueueOverride = f.id + "-absent"
	started := time.Now()
	result, err := f.run(t, input)
	require.Error(t, err)
	require.Less(t, time.Since(started), managedProofTimeout)
	require.Equal(t, "before", managedProofRead(t, f.manager.copyPath(result.Saved), "content.txt"))
	_, err = os.Stat(filepath.Join(f.manager.copyPath(result.Saved), "workspaces", "working", "workspace", "attempts.txt"))
	require.True(t, os.IsNotExist(err))
}

func TestManagedWorkspaceCollectsAfterWorkerProcessDies(t *testing.T) {
	f := newManagedProofFixture(t, managedworkspace.EndpointA)
	input := f.input(1)
	input.Wait = true
	ctx, cancel := context.WithTimeout(context.Background(), managedProofTimeout)
	defer cancel()
	run, err := f.connection.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID: f.id, TaskQueue: f.queue, WorkflowExecutionTimeout: managedProofTimeout,
	}, managedProofWorkflowName, input)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		description, err := f.connection.DescribeWorkflowExecution(ctx, f.id, run.GetRunID())
		if err != nil {
			return false
		}
		for _, pending := range description.GetPendingActivities() {
			if pending.GetActivityType().GetName() == managedworkspace.ActivityName && pending.GetLastHeartbeatTime() != nil {
				return true
			}
		}
		return false
	}, managedProofTaskTimeout, managedProofRetry)
	compose(t, "kill", "-s", "SIGKILL", "workspace-proof-a")
	t.Cleanup(func() { compose(t, "start", "workspace-proof-a") })
	var result workspaceflow.Result
	require.Error(t, run.Get(ctx, &result), "native activity must retain its finite timeout")
	ref := workspaceflow.CopyRef{ExecutionID: f.id, Group: managedworkspace.Group, RunID: run.GetRunID(), StepID: "implement", Visit: 1}
	require.Equal(t, "after", managedProofRead(t, f.manager.copyPath(ref), "content.txt"))
	require.Equal(t, "1\n", managedProofRead(t, f.manager.copyPath(ref), "attempts.txt"))
	require.Equal(t, int32(1), f.manager.saveCalls.Load(), "the separate helper must collect while the Temporal worker is stopped")
}

func TestManagedWorkspaceRetriesPartiallyCollectedDirectory(t *testing.T) {
	f := newManagedProofFixture(t, managedworkspace.EndpointA)
	f.manager.interruptSaveOnce = true
	payload := bytes.Repeat([]byte("a"), managedProofPayloadSize)
	require.NoError(t, os.WriteFile(filepath.Join(f.manager.seed, "workspaces", "working", "workspace", managedProofLargeFile), payload, 0600))
	result, err := f.run(t, f.input(1))
	require.NoError(t, err)
	require.True(t, f.manager.partialInterrupted.Load(), "the fault must occur after rsync creates its partial file")
	require.Equal(t, int32(2), f.manager.saveCalls.Load())
	require.Equal(t, "1\n", managedProofRead(t, f.manager.copyPath(result.Saved), "attempts.txt"))
	collected, err := os.ReadFile(filepath.Join(f.manager.copyPath(result.Saved), "workspaces", "working", "workspace", managedProofLargeFile))
	require.NoError(t, err)
	require.Equal(t, payload, collected)
}

func TestManagedWorkspaceHelperRejectsTaskExecution(t *testing.T) {
	_ = newManagedProofFixture(t, managedworkspace.EndpointA)
	ctx, cancel := context.WithTimeout(context.Background(), managedProofTaskTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, "ssh", "-i", managedworkspace.SSHClientKey,
		"-p", managedworkspace.SSHPort, "-o", "UserKnownHostsFile="+managedworkspace.SSHKnownHosts,
		"-o", "StrictHostKeyChecking=yes", "-o", "BatchMode=yes", "worker@"+managedworkspace.EndpointA, "echo unauthorized-command")
	output, err := command.CombinedOutput()
	require.Error(t, err, "the helper must not provide a task execution shell")
	require.NotEqual(t, "unauthorized-command", strings.TrimSpace(string(output)))
	compose(t, "exec", "-T", "workspace-proof-a", "test", "!", "-f", managedworkspace.SSHClientKey)
}

func TestManagedWorkspaceResetRetriesCollectionWithoutBusiness(t *testing.T) {
	f := newManagedProofFixture(t, managedworkspace.EndpointA)
	f.manager.rejectSaves.Store(true)
	failed, err := f.run(t, f.input(1))
	require.ErrorContains(t, err, "rsync workspace")
	require.Zero(t, f.manager.cleanupCalls.Load(), "failed collection must retain the worker files")
	ctx, cancel := context.WithTimeout(context.Background(), managedProofTimeout)
	defer cancel()
	workflowID := f.id + "-1"
	history := f.connection.GetWorkflowHistory(ctx, workflowID, failed.Saved.RunID, false, enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
	var resetPoint int64
	for history.HasNext() {
		event, err := history.Next()
		require.NoError(t, err)
		if event.GetWorkflowTaskCompletedEventAttributes() != nil {
			resetPoint = event.GetEventId()
		}
		if scheduled := event.GetActivityTaskScheduledEventAttributes(); scheduled != nil && scheduled.GetActivityType().GetName() == workspaceflow.SaveActivity {
			break
		}
	}
	require.Positive(t, resetPoint, "reset must preserve the business result and retry only collection")
	f.manager.rejectSaves.Store(false)
	reset, err := f.connection.WorkflowService().ResetWorkflowExecution(ctx, &workflowservice.ResetWorkflowExecutionRequest{
		Namespace:         env("TEMPORAL_NAMESPACE", "default"),
		WorkflowExecution: &commonpb.WorkflowExecution{WorkflowId: workflowID, RunId: failed.Saved.RunID},
		Reason:            "retry failed workspace collection", WorkflowTaskFinishEventId: resetPoint, RequestId: uuid.NewString(),
	})
	require.NoError(t, err)
	var recovered workspaceflow.Result
	require.NoError(t, f.connection.GetWorkflow(ctx, workflowID, reset.GetRunId()).Get(ctx, &recovered))
	require.NotEqual(t, failed.Saved.RunID, recovered.Saved.RunID)
	require.Equal(t, "1\n", managedProofRead(t, f.manager.copyPath(recovered.Saved), "attempts.txt"))
	require.Equal(t, int32(3), f.manager.saveCalls.Load())
	require.Equal(t, int32(1), f.manager.cleanupCalls.Load())
}

func TestManagedWorkspaceResetReplaysEarlierSavedCopies(t *testing.T) {
	f := newManagedProofFixture(t, managedworkspace.EndpointA)
	f.manager.rejectSaveVisit.Store(2)
	input := f.input(1)
	input.SecondStep = true
	failed, err := f.run(t, input)
	require.ErrorContains(t, err, "rsync workspace")
	ctx, cancel := context.WithTimeout(context.Background(), managedProofTimeout)
	defer cancel()
	workflowID := f.id + "-1"
	history := f.connection.GetWorkflowHistory(ctx, workflowID, failed.Saved.RunID, false, enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
	var resetPoint int64
	for history.HasNext() {
		event, err := history.Next()
		require.NoError(t, err)
		if event.GetWorkflowTaskCompletedEventAttributes() != nil {
			resetPoint = event.GetEventId()
		}
		if scheduled := event.GetActivityTaskScheduledEventAttributes(); scheduled != nil && scheduled.GetActivityId() == "implement/2/1/workspace-save" {
			break
		}
	}
	require.Positive(t, resetPoint)
	f.manager.rejectSaveVisit.Store(0)
	reset, err := f.connection.WorkflowService().ResetWorkflowExecution(ctx, &workflowservice.ResetWorkflowExecutionRequest{
		Namespace: env("TEMPORAL_NAMESPACE", "default"), WorkflowExecution: &commonpb.WorkflowExecution{WorkflowId: workflowID, RunId: failed.Saved.RunID},
		Reason: "retry second collection while retaining first checkpoint", WorkflowTaskFinishEventId: resetPoint, RequestId: uuid.NewString(),
	})
	require.NoError(t, err)
	var recovered workspaceflow.Result
	require.NoError(t, f.connection.GetWorkflow(ctx, workflowID, reset.GetRunId()).Get(ctx, &recovered))
	require.Equal(t, reset.GetRunId(), recovered.Saved.RunID)
	require.Equal(t, "1\n1\n", managedProofRead(t, f.manager.copyPath(recovered.Saved), "attempts.txt"))
	firstCopy := recovered.Saved
	firstCopy.RunID = failed.Saved.RunID
	firstCopy.Visit = 1
	require.Equal(t, "after", managedProofRead(t, f.manager.copyPath(firstCopy), "content.txt"))
}
