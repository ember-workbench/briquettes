package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	temporalworker "go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
	"github.com/ember-workbench/briquettes/internal/workspacemanager"
	"github.com/ember-workbench/briquettes/pkg/rsync"
	"github.com/ember-workbench/briquettes/tests/fixtures/managedworkspace"
)

func simpleSessionInput(f *affinityFixture, id, step string) nativeTransferInput {
	inv := workspaceInvocation(step, 1)
	inv.ExecutionID = id
	return nativeTransferInput{Prompt: "first-state", Request: workspaceflow.Request{Setup: workspaceflow.SetupInput{Invocation: inv, Group: "development", Names: []string{"working"}}, ActivityID: steps.ActivityID(inv, "1"), WorkerQueue: managedworkspace.SharedQueue, SessionOptions: workflow.SessionOptions{CreationTimeout: time.Minute, ExecutionTimeout: 2 * time.Minute, HeartbeatTimeout: 3 * time.Second}, ManagerOptions: workflow.ActivityOptions{TaskQueue: f.managerQueue, StartToCloseTimeout: time.Minute, ScheduleToCloseTimeout: time.Minute, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 1}}}}
}

func startSessionRun(t *testing.T, f *affinityFixture, id string, input nativeTransferInput) client.WorkflowRun {
	t.Helper()
	run, err := f.connection.ExecuteWorkflow(context.Background(), client.StartWorkflowOptions{ID: id, TaskQueue: f.workflowQueue, WorkflowExecutionTimeout: 2 * time.Minute}, nativeTransferWorkflow, input)
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.connection.CancelWorkflow(context.Background(), run.GetID(), run.GetRunID()) })
	return run
}

func TestCancelledSessionRemainsExclusiveThroughCollection(t *testing.T) {
	f := newAffinityFixture(t, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	gate := &collectionGate{step: "cancelled", entered: make(chan workspaceflow.SaveInput, 1), release: make(chan struct{})}
	var release sync.Once
	t.Cleanup(func() { release.Do(func() { close(gate.release) }) })
	f.saveGate.Store(gate)
	firstInput := simpleSessionInput(f, f.workflowQueue+"-first", "cancelled")
	firstInput.Wait = true
	first := startSessionRun(t, f, firstInput.Request.Setup.Invocation.ExecutionID, firstInput)
	require.Eventually(t, func() bool {
		described, err := f.connection.DescribeWorkflowExecution(ctx, first.GetID(), first.GetRunID())
		if err != nil {
			return false
		}
		for _, pending := range described.PendingActivities {
			if pending.ActivityType.GetName() == managedworkspace.ActivityName && pending.HeartbeatDetails != nil {
				return true
			}
		}
		return false
	}, time.Minute, 100*time.Millisecond)
	require.NoError(t, f.connection.CancelWorkflow(ctx, first.GetID(), first.GetRunID()))
	var collecting workspaceflow.SaveInput
	select {
	case collecting = <-gate.entered:
	case <-ctx.Done():
		t.Fatal("cancelled work never reached collection")
	}
	require.True(t, collecting.BusinessFailed)
	secondInput := simpleSessionInput(f, f.workflowQueue+"-second", "competing")
	second := startSessionRun(t, f, secondInput.Request.Setup.Invocation.ExecutionID, secondInput)
	// Five seconds exceeds the configured native session heartbeat interval.
	// The real session worker must retain its token while collection is blocked.
	require.Never(t, func() bool {
		history := f.connection.GetWorkflowHistory(ctx, second.GetID(), second.GetRunID(), false, enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
		for history.HasNext() {
			event, err := history.Next()
			require.NoError(t, err)
			if scheduled := event.GetActivityTaskScheduledEventAttributes(); scheduled != nil && scheduled.ActivityType.GetName() == workspaceflow.DescribeActivity {
				return true
			}
		}
		return false
	}, 5*time.Second, 100*time.Millisecond, "a competing flow acquired the worker before collection completed")
	release.Do(func() { close(gate.release) })
	var result workspaceflow.Result
	require.Error(t, first.Get(ctx, nil))
	require.NoError(t, second.Get(ctx, &result))
	saved := workspaceflow.CopyRef{ExecutionID: collecting.Invocation.ExecutionID, Group: collecting.Group, RunID: collecting.RunID, StepID: collecting.Invocation.StepID, Visit: collecting.Invocation.Visit}
	path, err := f.manager.CopyPath(saved)
	require.NoError(t, err)
	require.Equal(t, "first-state", managedProofRead(t, path, managedworkspace.ContentFile))
}

func TestProductionSessionResetCollectsWithoutRepeatingBusiness(t *testing.T) {
	f := newAffinityFixture(t, 2)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	input := simpleSessionInput(f, f.workflowQueue+"-reset", "native")
	input.SecondStep = true
	f.rejectSaveVisit.Store(2)
	failed := startSessionRun(t, f, input.Request.Setup.Invocation.ExecutionID, input)
	require.ErrorContains(t, failed.Get(ctx, nil), "injected collection failure")
	history := f.connection.GetWorkflowHistory(ctx, failed.GetID(), failed.GetRunID(), false, enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
	var resetPoint int64
	for history.HasNext() {
		event, err := history.Next()
		require.NoError(t, err)
		if event.GetWorkflowTaskCompletedEventAttributes() != nil {
			resetPoint = event.EventId
		}
		if scheduled := event.GetActivityTaskScheduledEventAttributes(); scheduled != nil && scheduled.ActivityId == "native/2/1/workspace-save" {
			break
		}
	}
	require.Positive(t, resetPoint)
	f.rejectSaveVisit.Store(0)
	reset, err := f.connection.WorkflowService().ResetWorkflowExecution(ctx, &workflowservice.ResetWorkflowExecutionRequest{Namespace: env("TEMPORAL_NAMESPACE", "default"), WorkflowExecution: &commonpb.WorkflowExecution{WorkflowId: failed.GetID(), RunId: failed.GetRunID()}, Reason: "retry collection after completed business work", WorkflowTaskFinishEventId: resetPoint, RequestId: uuid.NewString()})
	require.NoError(t, err)
	var recovered workspaceflow.Result
	require.NoError(t, f.connection.GetWorkflow(ctx, failed.GetID(), reset.RunId).Get(ctx, &recovered))
	require.Equal(t, reset.RunId, recovered.Saved.RunID)
	path, err := f.manager.CopyPath(recovered.Saved)
	require.NoError(t, err)
	require.Equal(t, "1\n1\n", managedProofRead(t, path, managedworkspace.AttemptFile))
	earlier := recovered.Saved
	earlier.RunID = failed.GetRunID()
	earlier.Visit = 1
	earlierPath, err := f.manager.CopyPath(earlier)
	require.NoError(t, err)
	require.NotEqual(t, filepath.Clean(path), filepath.Clean(earlierPath))
	require.NoDirExists(t, earlierPath, "the superseded payload is retired after replacement")
	input.SecondStep = false
	input.Request.Setup.Source = &recovered.Saved
	input.Request.Setup.Invocation.Visit = 3
	input.Request.ActivityID = steps.ActivityID(input.Request.Setup.Invocation, "1")
	input.Prompt, input.Expected = "third-state", "second-state"
	resumed := startSessionRun(t, f, failed.GetID()+"-restored", input)
	var final workspaceflow.Result
	require.NoError(t, resumed.Get(ctx, &final))
	finalPath, err := f.manager.CopyPath(final.Saved)
	require.NoError(t, err)
	require.Equal(t, "1\n1\n1\n", managedProofRead(t, finalPath, managedworkspace.AttemptFile))
}

func TestWorkerReplacementRestoresLastSavedCopyWithinSameVisit(t *testing.T) {
	f := newAffinityFixture(t, 2)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	seedInput := simpleSessionInput(f, f.workflowQueue+"-recover", "seed")
	seedInput.Prompt = "saved-state"
	seed := startSessionRun(t, f, seedInput.Request.Setup.Invocation.ExecutionID, seedInput)
	var seeded workspaceflow.Result
	require.NoError(t, seed.Get(ctx, &seeded))
	input := simpleSessionInput(f, seedInput.Request.Setup.Invocation.ExecutionID, "recover")
	input.Request.Setup.Source = &seeded.Saved
	input.Expected, input.Prompt, input.Wait = "saved-state", "recovered-state", true
	// Session liveness expires later than the business heartbeat. Recovery must
	// wait for that evidence rather than failing on the first collection error.
	input.Request.SessionOptions.HeartbeatTimeout = 10 * time.Second
	run := startSessionRun(t, f, seed.GetID()+"-replacement", input)
	require.Eventually(t, func() bool {
		described, err := f.connection.DescribeWorkflowExecution(ctx, run.GetID(), run.GetRunID())
		if err != nil {
			return false
		}
		for _, pending := range described.PendingActivities {
			if pending.ActivityType.GetName() == managedworkspace.ActivityName && pending.HeartbeatDetails != nil {
				return true
			}
		}
		return false
	}, time.Minute, 100*time.Millisecond)
	var target workspaceflow.Target
	history := f.connection.GetWorkflowHistory(ctx, run.GetID(), run.GetRunID(), false, enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
	scheduled := map[int64]string{}
	for history.HasNext() {
		event, err := history.Next()
		require.NoError(t, err)
		if a := event.GetActivityTaskScheduledEventAttributes(); a != nil {
			scheduled[event.EventId] = a.ActivityType.GetName()
		}
		if a := event.GetActivityTaskCompletedEventAttributes(); a != nil && scheduled[a.ScheduledEventId] == workspaceflow.DescribeActivity {
			require.NoError(t, converter.GetDefaultDataConverter().FromPayloads(a.Result, &target))
		}
	}
	service := f.replicas[target.ID]
	require.NotEmpty(t, service)
	compose(t, "kill", "--signal", "KILL", service)
	compose(t, "stop", target.Endpoint)
	t.Cleanup(func() { compose(t, "up", "-d", "--wait", service, target.Endpoint) })
	var result workspaceflow.Result
	require.NoError(t, run.Get(ctx, &result))
	require.Equal(t, "recover", result.Saved.StepID)
	require.Equal(t, 1, result.Saved.Visit, "session recovery must not consume a graph visit")
	path, err := f.manager.CopyPath(result.Saved)
	require.NoError(t, err)
	require.Equal(t, "recovered-state", managedProofRead(t, path, managedworkspace.ContentFile))
	// Original worker's partial attempt must not be used as the recovery source.
	require.Equal(t, "1\n1\n", managedProofRead(t, path, managedworkspace.AttemptFile))
	var host string
	require.NoError(t, json.Unmarshal(result.Output.Exports["host"], &host))
	require.NotEmpty(t, host)
	require.NotEqual(t, target.ID, host, "a lost pod must recover on another available worker")
}

func TestPublishedSaveLostReplySurvivesSessionReplacement(t *testing.T) {
	f := newAffinityFixture(t, 2)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	input := simpleSessionInput(f, f.workflowQueue+"-lost-save-reply", "save-recovery")
	// Logical result is stable across workers, as for receipt-backed production
	// activities. Transfer target identity is deliberately different on recovery.
	input.StableOutput = true
	gate := &collectionGate{step: "save-recovery", entered: make(chan workspaceflow.SaveInput, 1), release: make(chan struct{})}
	var release sync.Once
	t.Cleanup(func() { release.Do(func() { close(gate.release) }) })
	f.saveReplyGate.Store(gate)
	run := startSessionRun(t, f, input.Request.Setup.Invocation.ExecutionID, input)
	var completed workspaceflow.SaveInput
	select {
	case completed = <-gate.entered:
	case <-ctx.Done():
		t.Fatal("Save did not reach published-but-unacknowledged boundary")
	}
	service := f.replicas[completed.Target.ID]
	require.NotEmpty(t, service)
	compose(t, "kill", "--signal", "KILL", service)
	compose(t, "stop", completed.Target.Endpoint)
	t.Cleanup(func() { compose(t, "up", "-d", "--wait", service, completed.Target.Endpoint) })
	release.Do(func() { close(gate.release) })
	var result workspaceflow.Result
	require.NoError(t, run.Get(ctx, &result))
	require.Equal(t, "completed", result.Output.Outcome)
	require.Equal(t, 1, result.Saved.Visit)
	path, err := f.manager.CopyPath(result.Saved)
	require.NoError(t, err)
	require.Equal(t, input.Prompt, managedProofRead(t, path, managedworkspace.ContentFile))
	require.Equal(t, "1\n", managedProofRead(t, path, managedworkspace.AttemptFile), "acknowledgement from the replacement must not overwrite completed state")
	targets := map[string]bool{}
	history := f.connection.GetWorkflowHistory(ctx, run.GetID(), run.GetRunID(), false, enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
	for history.HasNext() {
		event, err := history.Next()
		require.NoError(t, err)
		if scheduled := event.GetActivityTaskScheduledEventAttributes(); scheduled != nil && scheduled.ActivityType.GetName() == workspaceflow.SaveActivity {
			var call workspaceflow.SaveInput
			require.NoError(t, converter.GetDefaultDataConverter().FromPayloads(scheduled.Input, &call))
			targets[call.Target.ID] = true
		}
	}
	require.Len(t, targets, 2, "the completed Save must be acknowledged from a different worker session")
}

func TestCancellationStopsInProgressWorkspaceTransfer(t *testing.T) {
	f := newAffinityFixture(t, 2)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(listener.Close) // Best-effort cleanup.
	accepted := make(chan net.Conn, 1)
	closed := make(chan struct{})
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		accepted <- conn
		_, _ = io.Copy(io.Discard, conn) // Accept TCP but never answer SSH's handshake.
		close(closed)
	}()
	manager, err := workspacemanager.New(workspacemanager.Config{Root: t.TempDir(), Transfer: rsync.Client{KeyFile: managedworkspace.SSHClientKey, KnownHosts: managedworkspace.SSHKnownHosts, Port: fmt.Sprint(listener.Addr().(*net.TCPAddr).Port)}})
	require.NoError(t, err)
	queue := f.workflowQueue + "-blocked-transfer"
	management := temporalworker.New(f.connection, queue, temporalworker.Options{MaxHeartbeatThrottleInterval: workspacemanager.HeartbeatInterval})
	management.RegisterActivityWithOptions(manager.Setup, activity.RegisterOptions{Name: workspaceflow.SetupActivity})
	require.NoError(t, management.Start())
	defer management.Stop()
	businessQueue := f.workflowQueue + "-blocked-business"
	business := temporalworker.New(f.connection, businessQueue, temporalworker.Options{EnableSessionWorker: true, MaxConcurrentSessionExecutionSize: 1})
	business.RegisterActivityWithOptions(func(context.Context, workspaceflow.DescribeInput) (workspaceflow.Target, error) {
		return workspaceflow.Target{ID: "blocked", Queue: businessQueue, Endpoint: "127.0.0.1", Generation: "boot"}, nil
	}, activity.RegisterOptions{Name: workspaceflow.DescribeActivity})
	require.NoError(t, business.Start())
	defer business.Stop()
	input := simpleSessionInput(f, f.workflowQueue+"-cancel-setup", "setup")
	input.Request.WorkerQueue, input.Request.ManagerOptions.TaskQueue = businessQueue, queue
	run := startSessionRun(t, f, input.Request.Setup.Invocation.ExecutionID, input)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	select {
	case conn := <-accepted:
		defer func(close func() error) { _ = close() }(conn.Close) // Best-effort cleanup.
	case <-ctx.Done():
		t.Fatal("Setup never opened its SSH connection")
	}
	require.NoError(t, f.connection.CancelWorkflow(ctx, run.GetID(), run.GetRunID()))
	require.True(t, temporal.IsCanceledError(run.Get(ctx, nil)), "cancellation must complete while SSH is blocked")
	select {
	case <-closed:
	case <-ctx.Done():
		t.Fatal("cancelled Setup left its SSH process running")
	}
}
