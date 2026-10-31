package integration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
	"github.com/ember-workbench/briquettes/internal/workspacemanager"
	"github.com/ember-workbench/briquettes/pkg/rsync"
	"github.com/ember-workbench/briquettes/tests/fixtures/managedworkspace"
	"go.temporal.io/sdk/activity"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	temporalworker "go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	workerhost "github.com/ember-workbench/briquettes/internal/worker"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/orchestrator"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

const (
	affinityWorkspaceType     = "fixture.workspace"
	affinityExternalType      = "fixture.external"
	affinityWorkspaceActivity = managedworkspace.ActivityName
	affinityExternalActivity  = "ExternalAffinityProbeV1"
	affinityWorkflowName      = "WorkspaceAffinityProbeWorkflow"
	affinityMarkerFile        = "marker.txt"
	affinityWrite             = "write"
	affinityRead              = "read"
	affinityHostField         = "host"
	affinityActionField       = "action"
	affinityWorkspaceField    = "workspace"
	affinityEventBuffer       = 16
	affinityWorkflowTimeout   = 2 * time.Minute
	affinityWaitTimeout       = time.Minute
)

type affinityInput struct {
	steps.Invocation
	Workspace    *workspace.ID `json:"workspace,omitempty"`
	Action       string        `json:"action,omitempty"`
	SelectedHost string        `json:"selected_host,omitempty"`
}

type affinityResult struct {
	Outcome   string        `json:"outcome"`
	Host      string        `json:"host"`
	Workspace *workspace.ID `json:"workspace,omitempty"`
}

type affinityExecutor struct{ files bool }

func (e affinityExecutor) Execute(ctx workflow.Context, r steps.ExecutionRequest) (steps.Result, error) {
	input := r.Input.(affinityInput)
	input.Invocation = r.Invocation
	if e.files {
		id := workspace.For(r.Invocation, r.WorkspaceGroup, r.WorkspaceName)
		input.Workspace = &id
	}
	name := affinityExternalActivity
	if e.files {
		name = affinityWorkspaceActivity
	}
	call := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		ActivityID:             r.ActivityID,
		TaskQueue:              r.Queue,
		StartToCloseTimeout:    r.Timeout,
		ScheduleToCloseTimeout: r.ScheduleTimeout,
		RetryPolicy:            &temporal.RetryPolicy{MaximumAttempts: int32(r.Attempts)},
		WaitForCancellation:    true,
	})

	var raw json.RawMessage
	if e.files {
		native := managedworkspace.Input{Invocation: r.Invocation, Workspace: *input.Workspace, Value: input.ExecutionID}
		if input.Action == affinityRead {
			native.Expected = input.ExecutionID
		}
		var output managedworkspace.Output
		if err := workflow.ExecuteActivity(call, name, native).Get(ctx, &output); err != nil {
			return steps.Result{}, err
		}
		raw, _ = json.Marshal(affinityResult{Outcome: output.Outcome, Host: output.Host, Workspace: input.Workspace})
	} else if err := workflow.ExecuteActivity(call, name, input).Get(ctx, &raw); err != nil {
		return steps.Result{}, err
	}

	return affinityDescriptor(e.files).DecodeResult(raw)
}

func affinityDescriptor(files bool) steps.Descriptor {
	stepType, name := affinityExternalType, affinityExternalActivity
	outputs := map[string]steps.ValueType{affinityHostField: steps.String}
	if files {
		stepType, name = affinityWorkspaceType, affinityWorkspaceActivity
		outputs[affinityWorkspaceField] = workspace.ValueType
	}
	return steps.Descriptor{
		Type: stepType,
		Contract: steps.Contract{
			RequiresWorkspace: files,
			Inputs: map[string]steps.Field{
				affinityActionField: {Type: steps.String, Optional: true},
				"selected_host":     {Type: steps.String, Optional: true},
			},
			Outputs:  outputs,
			Outcomes: []string{"completed"},
		},
		Phases: steps.ActivityPhases(name, func() steps.Descriptor {
			return affinityDescriptor(files)
		}),
		Input: func(inv steps.Invocation, fields map[string]json.RawMessage) (any, error) {
			input := affinityInput{Invocation: inv}
			if raw, ok := fields[affinityActionField]; ok {
				if err := json.Unmarshal(raw, &input.Action); err != nil {
					return nil, err
				}
			}
			if raw, ok := fields["selected_host"]; ok {
				if err := json.Unmarshal(raw, &input.SelectedHost); err != nil {
					return nil, err
				}
			}
			return input, nil
		},
	}
}

type affinityEvent struct{ execution, host, workspace string }
type collectionGate struct {
	step    string
	entered chan workspaceflow.SaveInput
	release chan struct{}
}

type affinityFixture struct {
	connection      client.Client
	workflowQueue   string
	workerQueue     string
	externalQueue   string
	managerQueue    string
	manager         *workspacemanager.Manager
	saveGate        atomic.Pointer[collectionGate]
	saveReplyGate   atomic.Pointer[collectionGate]
	rejectSaveVisit atomic.Int32
	replicas        map[string]string
	waiting         chan affinityEvent
	release         chan struct{}
}

func newAffinityFixture(t *testing.T, replicas int) *affinityFixture {
	t.Helper()
	if os.Getenv("FACTORY_INTEGRATION") != "1" {
		t.Skip("requires isolated Temporal integration stack")
	}
	ctx, cancel := context.WithTimeout(context.Background(), affinityWaitTimeout)
	defer cancel()
	connection, err := client.DialContext(ctx, client.Options{
		HostPort:  env("TEMPORAL_ADDRESS", "localhost:17233"),
		Namespace: env("TEMPORAL_NAMESPACE", "default"),
	})
	require.NoError(t, err)
	t.Cleanup(connection.Close)
	suffix := fmt.Sprintf("affinity-%d", time.Now().UnixNano())
	f := &affinityFixture{
		connection:    connection,
		workflowQueue: suffix + "-workflow",
		workerQueue:   managedworkspace.SharedQueue,
		externalQueue: suffix + "-external",
		replicas:      map[string]string{"worker-a": "workspace-proof-a", "worker-b": "workspace-proof-b"},
		waiting:       make(chan affinityEvent, affinityEventBuffer),
		release:       make(chan struct{}, affinityEventBuffer),
	}

	if replicas == 1 {
		compose(t, "stop", "workspace-proof-b")
		t.Cleanup(func() { compose(t, "start", "workspace-proof-b") })
	}
	manager, err := workspacemanager.New(workspacemanager.Config{Root: t.TempDir(), Transfer: rsync.Client{KeyFile: managedworkspace.SSHClientKey, KnownHosts: managedworkspace.SSHKnownHosts}})
	require.NoError(t, err)
	f.manager = manager
	managerQueue := suffix + "-manager"
	f.managerQueue = managerQueue
	management := temporalworker.New(connection, managerQueue, temporalworker.Options{})
	management.RegisterActivityWithOptions(manager.Setup, activity.RegisterOptions{Name: workspaceflow.SetupActivity})
	management.RegisterActivityWithOptions(func(ctx context.Context, input workspaceflow.SaveInput) (workspaceflow.CopyRef, error) {
		if visit := f.rejectSaveVisit.Load(); visit > 0 && input.Invocation.Visit >= int(visit) {
			return workspaceflow.CopyRef{}, errors.New("injected collection failure")
		}
		if gate := f.saveGate.Load(); gate != nil && gate.step == input.Invocation.StepID {
			select {
			case gate.entered <- input:
			default:
			}
			select {
			case <-gate.release:
			case <-ctx.Done():
				return workspaceflow.CopyRef{}, ctx.Err()
			}
		}
		saved, err := manager.Save(ctx, input)
		if err == nil {
			if gate := f.saveReplyGate.Load(); gate != nil && gate.step == input.Invocation.StepID && f.saveReplyGate.CompareAndSwap(gate, nil) {
				gate.entered <- input
				select {
				case <-gate.release:
					return workspaceflow.CopyRef{}, errors.New("injected lost Save response")
				case <-ctx.Done():
					return workspaceflow.CopyRef{}, ctx.Err()
				}
			}
		}
		return saved, err
	}, activity.RegisterOptions{Name: workspaceflow.SaveActivity})
	management.RegisterActivityWithOptions(manager.Cleanup, activity.RegisterOptions{Name: workspaceflow.CleanupActivity})
	require.NoError(t, management.Start())
	t.Cleanup(management.Stop)

	external := func(ctx context.Context, input affinityInput) (affinityResult, error) {
		select {
		case f.waiting <- affinityEvent{execution: input.ExecutionID, host: input.SelectedHost}:
		case <-ctx.Done():
			return affinityResult{}, ctx.Err()
		}
		select {
		case <-f.release:
			return affinityResult{Outcome: "completed", Host: "github"}, nil
		case <-ctx.Done():
			return affinityResult{}, ctx.Err()
		}
	}
	externalDescriptor := definition.WorkerDescriptor{
		ID:       "github",
		Queue:    f.externalQueue,
		Revision: "1",
	}
	externalHost, err := workerhost.New(connection, externalDescriptor,
		workerhost.Activity(affinityExternalActivity, external))
	require.NoError(t, err)
	require.NoError(t, externalHost.Start())
	t.Cleanup(externalHost.Stop)
	host, err := orchestrator.New(managerQueue,
		orchestrator.StepRegistration{
			Descriptor: affinityDescriptor(true),
			Executor:   affinityExecutor{files: true},
		},
		orchestrator.StepRegistration{
			Descriptor: affinityDescriptor(false),
			Executor:   affinityExecutor{files: false},
		},
	)
	require.NoError(t, err)
	workflowWorker := temporalworker.New(connection, f.workflowQueue, temporalworker.Options{})
	workflowWorker.RegisterWorkflowWithOptions(host.Workflow, workflow.RegisterOptions{Name: affinityWorkflowName})
	workflowWorker.RegisterWorkflowWithOptions(nativeTransfer, workflow.RegisterOptions{Name: nativeTransferWorkflow})
	require.NoError(t, workflowWorker.Start())
	t.Cleanup(workflowWorker.Stop)
	return f
}

func (f *affinityFixture) start(t *testing.T, id string) client.WorkflowRun {
	t.Helper()
	binding := func(action string) map[string]steps.Binding {
		raw, err := json.Marshal(action)
		require.NoError(t, err)
		return map[string]steps.Binding{affinityActionField: {Value: raw}}
	}
	snapshot := executionmodel.Snapshot{
		ExecutionID: id,
		Digest:      "affinity",
		Definition: definition.Definition{
			Name:     "affinity",
			Start:    "write",
			Outcomes: []string{"done"},
			Defaults: definition.StepPolicy{
				Timeout:         "30s",
				ScheduleTimeout: "1m",
				Attempts:        1,
				MaxVisits:       1,
				OnLimit:         "end:done",
			},
			Workspaces: map[string]definition.Workspace{
				"working": {Worker: "development"},
				"clean":   {Worker: "development"},
			},
			Steps: []definition.Step{
				{
					ID: "write", Type: affinityWorkspaceType,
					Worker: "development", Workspace: "working",
					With:   binding(affinityWrite),
					Routes: map[string]string{"completed": "clean"},
				},
				{
					ID: "clean", Type: affinityWorkspaceType,
					Worker: "development", Workspace: "clean",
					With:   binding(affinityWrite),
					Routes: map[string]string{"completed": "external"},
				},
				{
					ID: "external", Type: affinityExternalType,
					Worker: "github",
					With:   map[string]steps.Binding{"selected_host": {From: "steps.clean.host"}},
					Routes: map[string]string{"completed": "read"},
				},
				{
					ID: "read", Type: affinityWorkspaceType,
					Worker: "development", Workspace: "working",
					With:   binding(affinityRead),
					Routes: map[string]string{"completed": "end:done"},
				},
			},
		},
		Workers: map[string]definition.WorkerDescriptor{
			"development": {
				ID: "development", Queue: f.workerQueue,
				Revision: "1", WorkspaceGroup: "development",
			},
			"github": {ID: "github", Queue: f.externalQueue, Revision: "1"},
		},
	}
	options := client.StartWorkflowOptions{
		ID:                       id,
		TaskQueue:                f.workflowQueue,
		WorkflowExecutionTimeout: affinityWorkflowTimeout,
	}
	run, err := f.connection.ExecuteWorkflow(
		context.Background(), options, affinityWorkflowName, snapshot)
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), affinityWaitTimeout)
		defer cancel()
		_ = f.connection.CancelWorkflow(ctx, run.GetID(), run.GetRunID())
	})
	return run
}

func awaitAffinityWait(t *testing.T, f *affinityFixture, want string) affinityEvent {
	t.Helper()
	select {
	case got := <-f.waiting:
		require.Equal(t, want, got.execution)
		return got
	case <-time.After(affinityWaitTimeout):
		t.Fatal("workflow did not reach external wait")
	}
	return affinityEvent{}
}

func affinityHostResult(t *testing.T, visit steps.VisitResult) string {
	t.Helper()
	var host string
	require.NoError(t, json.Unmarshal(visit.Result.Exports[affinityHostField], &host))
	return host
}

func TestAffinityAcrossReplicasAndDirectories(t *testing.T) {
	f := newAffinityFixture(t, 2)
	id := f.workflowQueue + "-first"
	run := f.start(t, id)
	awaitAffinityWait(t, f, id)
	f.release <- struct{}{}
	ctx, cancel := context.WithTimeout(context.Background(), affinityWaitTimeout)
	defer cancel()
	var result executionmodel.Result
	require.NoError(t, run.Get(ctx, &result))
	require.Len(t, result.Visits, 4)
	require.Contains(t, f.replicas, affinityHostResult(t, result.Visits[0]))
	require.Contains(t, f.replicas, affinityHostResult(t, result.Visits[1]))
	require.Equal(t, "github", affinityHostResult(t, result.Visits[2]))
	require.Contains(t, f.replicas, affinityHostResult(t, result.Visits[3]))
}

func TestOneWorkerInterleavesWorkflowSessions(t *testing.T) {
	f := newAffinityFixture(t, 1)
	firstID, secondID := f.workflowQueue+"-first", f.workflowQueue+"-second"
	first := f.start(t, firstID)
	awaitAffinityWait(t, f, firstID)
	second := f.start(t, secondID)

	require.Eventually(t, func() bool {
		value, err := f.connection.QueryWorkflow(context.Background(), second.GetID(), second.GetRunID(), orchestrator.StatusQuery)
		if err != nil {
			return false
		}
		var progress executionmodel.Progress
		return value.Get(&progress) == nil && progress.Step == "external"
	}, affinityWaitTimeout, 50*time.Millisecond, "second workflow could not reuse the worker between steps")

	f.release <- struct{}{}
	f.release <- struct{}{}
	ctx, cancel := context.WithTimeout(context.Background(), affinityWaitTimeout)
	defer cancel()
	for _, run := range []client.WorkflowRun{first, second} {
		var result executionmodel.Result
		require.NoError(t, run.Get(ctx, &result))
		require.Equal(t, "done", result.Outcome)
	}
}

func TestNextStepRestoresOnAnotherWorkerAfterCompletedSession(t *testing.T) {
	f := newAffinityFixture(t, 2)
	id := f.workflowQueue + "-replacement"
	run := f.start(t, id)
	observed := awaitAffinityWait(t, f, id)
	service := f.replicas[observed.host]
	compose(t, "stop", service)
	t.Cleanup(func() { compose(t, "start", service) })
	f.release <- struct{}{}
	ctx, cancel := context.WithTimeout(context.Background(), affinityWaitTimeout)
	defer cancel()
	var result executionmodel.Result
	require.NoError(t, run.Get(ctx, &result))
	require.Equal(t, "done", result.Outcome)
	require.NotEqual(t, observed.host, affinityHostResult(t, result.Visits[3]))
}
