package coordination

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	enumspb "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/sandboxes"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

var sandboxReplayCases = []string{"prepared-completed", "late-creation-completed", "preparation-failed", "canceled-inflight"}

func replaySandboxHistory(t *testing.T, path string) {
	t.Helper()
	replayer := worker.NewWorkflowReplayer()
	replayer.RegisterWorkflowWithOptions(WorkItemWorkflow, workflow.RegisterOptions{Name: workflowName})
	require.NoError(t, replayer.ReplayWorkflowHistoryFromJSONFile(nil, path))
}

func TestWorkItemSandboxReplay(t *testing.T) {
	for _, name := range sandboxReplayCases {
		t.Run(name, func(t *testing.T) {
			replaySandboxHistory(t, filepath.Join("testdata", "sandbox-replay", name+".json"))
		})
	}
}

// TestCaptureSandboxReplayHistories is deliberately opt-in and never downloads tooling.
// Capture only against the pre-refactor revision recorded beside the fixtures.
func TestCaptureSandboxReplayHistories(t *testing.T) {
	if os.Getenv("RUN_SANDBOX_HISTORY_CAPTURE") != "1" {
		t.Skip("set RUN_SANDBOX_HISTORY_CAPTURE=1, TEMPORAL_CLI and SANDBOX_HISTORY_DIR")
	}
	cli, directory := os.Getenv("TEMPORAL_CLI"), os.Getenv("SANDBOX_HISTORY_DIR")
	require.NotEmpty(t, cli)
	require.NotEmpty(t, directory)
	require.NoError(t, os.MkdirAll(directory, 0o755))
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address := listener.Addr().String()
	require.NoError(t, listener.Close())
	startCtx, cancelStart := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancelStart()
	server, err := testsuite.StartDevServer(startCtx, testsuite.DevServerOptions{
		ExistingPath:  cli,
		ClientOptions: &client.Options{HostPort: address, Namespace: "default"},
		LogLevel:      "error",
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, server.Stop()) })
	tc := server.Client()
	for _, name := range sandboxReplayCases {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			created, release := make(chan struct{}), make(chan struct{})
			hold := name == "late-creation-completed" || name == "canceled-inflight"
			var clones, notices, deletions atomic.Int32
			queue := "sandbox-replay-" + name
			w := worker.New(tc, queue, worker.Options{})
			w.RegisterWorkflowWithOptions(WorkItemWorkflow, workflow.RegisterOptions{Name: workflowName})
			w.RegisterActivityWithOptions(func(ctx context.Context, _ sandboxes.CreateRequest) (sandboxes.RuntimeSandbox, error) {
				close(created)
				if hold {
					select {
					case <-release:
					case <-ctx.Done():
						return sandboxes.RuntimeSandbox{}, ctx.Err()
					}
				}
				if name == "preparation-failed" {
					return sandboxes.RuntimeSandbox{}, temporal.NewNonRetryableApplicationError("fake creation failure", "fake", nil)
				}
				return sandboxes.RuntimeSandbox{ID: "fake-box", State: "ready", ExpiresAt: time.Now().UTC().Add(time.Hour)}, nil
			}, activity.RegisterOptions{Name: createSandboxActivity})
			w.RegisterActivityWithOptions(func(context.Context, string, workitems.Repository) (string, error) {
				clones.Add(1)
				return "fake-clone", nil
			}, activity.RegisterOptions{Name: startCloneActivity})
			w.RegisterActivityWithOptions(func(context.Context, string, string) error { return nil },
				activity.RegisterOptions{Name: observeCloneActivity})
			w.RegisterActivityWithOptions(func(context.Context, kagent.ConversationNotice) (kagent.TaskRef, error) {
				notices.Add(1)
				return kagent.TaskRef{SessionID: caller().SessionID, TaskID: "fake-notice"}, nil
			}, activity.RegisterOptions{Name: notifySandboxActivity})
			w.RegisterActivityWithOptions(func(context.Context, string, string) error {
				deletions.Add(1)
				return nil
			}, activity.RegisterOptions{Name: deleteSandboxActivity})
			w.RegisterActivityWithOptions(func(context.Context, string, string) error { return nil },
				activity.RegisterOptions{Name: cancelRequestsActivity})
			require.NoError(t, w.Start())
			defer w.Stop()
			defer func() {
				select {
				case <-release:
				default:
					close(release)
				}
			}()
			run, err := tc.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: queue, TaskQueue: queue}, workflowName, sandboxInput())
			require.NoError(t, err)
			update := func(name string, result any, args ...any) {
				t.Helper()
				handle, err := tc.UpdateWorkflow(ctx, client.UpdateWorkflowOptions{
					WorkflowID: run.GetID(), RunID: run.GetRunID(), UpdateName: name,
					WaitForStage: client.WorkflowUpdateStageCompleted, Args: args,
				})
				require.NoError(t, err)
				require.NoError(t, handle.Get(ctx, result))
			}
			query := func() workitems.WorkItem {
				t.Helper()
				value, err := tc.QueryWorkflow(ctx, run.GetID(), run.GetRunID(), stateQuery)
				require.NoError(t, err)
				var item workitems.WorkItem
				require.NoError(t, value.Get(&item))
				return item
			}
			var requested sandboxes.RequestResponse
			update(requestSandboxUpdate, &requested, caller())
			require.Equal(t, "preparing", requested.Status)
			select {
			case <-created:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if !hold {
				require.Eventually(t, func() bool {
					item := query()
					return item.Sandbox.Status != "preparing" && notices.Load() == 1
				}, 10*time.Second, 10*time.Millisecond)
				before := query()
				if name == "preparation-failed" {
					require.Equal(t, "error", before.Sandbox.Status)
					require.Equal(t, "Sandbox creation did not finish successfully.", before.Sandbox.Error)
				} else {
					require.Equal(t, "prepared", before.Sandbox.Status)
				}
			}
			if name == "canceled-inflight" {
				require.NoError(t, tc.CancelWorkflow(ctx, run.GetID(), run.GetRunID()))
				require.Eventually(t, func() bool { return query().Status == "canceled" },
					10*time.Second, 10*time.Millisecond)
				require.Equal(t, "deleting", query().Sandbox.Status)
			} else {
				var completed workitems.WorkItem
				update(completeWorkItemUpdate, &completed, workitems.CompleteRequest{Summary: "Done"}, caller())
				require.Equal(t, "completed", completed.Status)
				require.Equal(t, "deleting", completed.Sandbox.Status)
			}
			close(release)
			var result workitems.WorkItem
			err = run.Get(ctx, &result)
			if name == "canceled-inflight" {
				require.True(t, temporal.IsCanceledError(err), "%v", err)
			} else {
				require.NoError(t, err)
			}
			retained := query()
			if name == "preparation-failed" {
				require.Equal(t, "error", retained.Sandbox.Status)
				require.Equal(t, "Sandbox creation returned no identity; deletion was not attempted. Recorded expiration still applies.", retained.Sandbox.Error)
				require.Zero(t, deletions.Load())
			} else {
				require.Equal(t, "deleted", retained.Sandbox.Status)
				require.EqualValues(t, 1, deletions.Load())
			}
			if hold {
				require.Zero(t, clones.Load())
				require.Zero(t, notices.Load())
			}
			history := &historypb.History{}
			iterator := tc.GetWorkflowHistory(ctx, run.GetID(), run.GetRunID(), false, enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
			for iterator.HasNext() {
				event, err := iterator.Next()
				require.NoError(t, err)
				history.Events = append(history.Events, event)
			}
			body, err := (protojson.MarshalOptions{Indent: "  "}).Marshal(history)
			require.NoError(t, err)
			path := filepath.Join(directory, name+".json")
			require.NoError(t, os.WriteFile(path, append(body, '\n'), 0o644))
			replaySandboxHistory(t, path)
		})
	}
}
