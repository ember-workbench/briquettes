package coordination

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/ember-workbench/briquettes/internal/sandboxes"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

func TestCompletionAcknowledgesBeforeSandboxDeletion(t *testing.T) {
	env := sandboxTestEnv()
	env.SetStartTime(time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC))
	env.RegisterActivityWithOptions(func(context.Context, string, string) error { return nil }, activity.RegisterOptions{Name: "DeleteSandbox"})
	env.OnActivity("DeleteSandbox", mock.Anything, "item-1", "box").After(10 * time.Second).Return(nil).Once()
	var done, again updateResult
	env.RegisterDelayedCallback(func() { env.UpdateWorkflow("request_sandbox", "request", &updateResult{}, caller()) }, time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("complete_work_item", "complete", &done, workitems.CompleteRequest{Summary: "Done"}, caller())
	}, 3*time.Second)
	env.RegisterDelayedCallback(func() {
		require.NoError(t, done.err)
		require.Equal(t, "completed", done.value.(workitems.WorkItem).Status)
		require.Equal(t, "deleting", done.value.(workitems.WorkItem).Sandbox.Status)
		env.UpdateWorkflow("complete_work_item", "repeat", &again, workitems.CompleteRequest{Summary: "Done"}, caller())
	}, 4*time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, sandboxInput())
	require.NoError(t, env.GetWorkflowError())
	var item workitems.WorkItem
	require.NoError(t, env.GetWorkflowResult(&item))
	require.Equal(t, "completed", item.Status)
	require.Equal(t, "Done", item.Completion.Summary)
	require.NotNil(t, item.Sandbox)
	require.Equal(t, "deleted", item.Sandbox.Status)
	require.Empty(t, item.Sandbox.Error)
	require.NoError(t, again.err)
	env.AssertExpectations(t)
}

func TestClosureSettlesPreparationAndCleansKnownIdentity(t *testing.T) {
	for _, closure := range []string{"complete", "cancel", "external cancel"} {
		for _, preparation := range []string{"ready", "clone failed", "late creation", "pending identity", "failed runtime", "expired", "unknown identity", "never requested"} {
			t.Run(closure+"/"+preparation, func(t *testing.T) {
				env := sandboxTestEnv()
				start := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
				env.SetStartTime(start)
				box := sandboxes.RuntimeSandbox{ID: "private-box", State: "ready", ExpiresAt: start.Add(time.Hour)}
				known := preparation != "unknown identity" && preparation != "never requested"
				conversations := 0
				env.RegisterActivityWithOptions(func(ctx context.Context, _, _ string) error {
					require.NoError(t, ctx.Err())
					conversations++
					return nil
				}, activity.RegisterOptions{Name: "CancelRequests"})
				created := false
				if preparation == "late creation" {
					env.RegisterActivityWithOptions(func(context.Context, sandboxes.CreateRequest) (sandboxes.RuntimeSandbox, error) {
						created = true
						return box, nil
					}, activity.RegisterOptions{Name: "CreateSandbox"})
					env.SetOnActivityStartedListener(func(info *activity.Info, _ context.Context, _ converter.EncodedValues) {
						if info.ActivityType.Name != "CreateSandbox" {
							return
						}
						switch closure {
						case "complete":
							env.UpdateWorkflow("complete_work_item", "late-close", &updateResult{}, workitems.CompleteRequest{Summary: "Done"}, caller())
						case "cancel":
							env.UpdateWorkflow("request_cancellation", "late-close", &updateResult{})
						case "external cancel":
							env.CancelWorkflow()
						}
					})
					env.OnActivity("StartSandboxClone", mock.Anything, mock.Anything, mock.Anything).Never()
					env.OnActivity("NotifySandboxOutcome", mock.Anything, mock.Anything).Never()
				} else if preparation == "unknown identity" {
					env.OnActivity("CreateSandbox", mock.Anything, mock.Anything).Return(sandboxes.RuntimeSandbox{}, temporal.NewNonRetryableApplicationError("response lost", "uncertain", nil)).Once()
				} else if preparation == "never requested" {
					env.OnActivity("CreateSandbox", mock.Anything, mock.Anything).Never()
				} else {
					if preparation == "pending identity" {
						box.State = "preparing"
						box.Operation = "pending"
					}
					if preparation == "failed runtime" {
						box.State = "failed"
					}
					if preparation == "expired" {
						box.ExpiresAt = start.Add(-time.Second)
					}
					env.OnActivity("CreateSandbox", mock.Anything, mock.Anything).Return(box, nil).Once()
					if preparation == "pending identity" {
						env.OnActivity("CreateSandbox", mock.Anything, mock.Anything).Return(sandboxes.RuntimeSandbox{}, temporal.NewNonRetryableApplicationError("operation failed", "failed", nil)).Once()
					}
					if preparation == "clone failed" {
						env.OnActivity("StartSandboxClone", mock.Anything, box.ID, mock.Anything).Return("", fmt.Errorf("clone failed")).Once()
					}
				}
				deleted := 0
				env.OnActivity("DeleteSandbox", mock.Anything, "item-1", "private-box").Return(func(ctx context.Context, _, _ string) error {
					require.NoError(t, ctx.Err())
					if preparation == "late creation" {
						require.True(t, created)
					}
					deleted++
					return nil
				}).Maybe()

				env.RegisterDelayedCallback(func() {
					if preparation != "never requested" {
						env.UpdateWorkflow("request_sandbox", "request", &updateResult{}, caller())
					}
				}, time.Second)
				env.RegisterDelayedCallback(func() {
					switch closure {
					case "complete":
						env.UpdateWorkflow("complete_work_item", "close", &updateResult{}, workitems.CompleteRequest{Summary: "Done"}, caller())
					case "cancel":
						env.UpdateWorkflow("request_cancellation", "close", &updateResult{})
					case "external cancel":
						env.CancelWorkflow()
					}
				}, 3*time.Second)
				env.ExecuteWorkflow(WorkItemWorkflow, sandboxInput())
				if closure == "complete" {
					require.NoError(t, env.GetWorkflowError())
				} else {
					require.True(t, temporal.IsCanceledError(env.GetWorkflowError()))
					require.Equal(t, 1, conversations)
				}
				value, err := env.QueryWorkflow("work_item")
				require.NoError(t, err)
				var item workitems.WorkItem
				require.NoError(t, value.Get(&item))
				if preparation == "never requested" {
					require.Nil(t, item.Sandbox)
				} else if known {
					require.Equal(t, "deleted", item.Sandbox.Status)
					require.Equal(t, 1, deleted)
				} else {
					require.Equal(t, "error", item.Sandbox.Status)
					require.Contains(t, item.Sandbox.Error, "no identity")
					require.Zero(t, deleted)
				}
				if closure == "complete" {
					require.Equal(t, "Done", item.Completion.Summary)
				} else {
					require.Equal(t, "canceled", item.Status)
					require.Nil(t, item.Completion)
				}
				// All public summaries exclude the private runtime identity.
				body, err := json.Marshal(item)
				require.NoError(t, err)
				require.NotContains(t, string(body), "private-box")
				env.AssertExpectations(t)
			})
		}
	}
}

type cleanupRuntimeFunc func(context.Context, string) error

func (f cleanupRuntimeFunc) Delete(ctx context.Context, id string) error { return f(ctx, id) }

func TestSandboxCleanupRetriesShareOneDurableBudget(t *testing.T) {
	for _, closure := range []string{"complete", "cancel"} {
		for _, outcome := range []string{"transient", "conflict", "permanent", "deadline"} {
			t.Run(closure+"/"+outcome, func(t *testing.T) {
				env := sandboxTestEnv()
				start := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
				env.SetStartTime(start)
				attempts := []activity.Info{}
				runtime := cleanupRuntimeFunc(func(ctx context.Context, id string) error {
					require.NoError(t, ctx.Err())
					require.Equal(t, "box", id)
					attempts = append(attempts, activity.GetInfo(ctx))
					if outcome == "permanent" {
						return status.Error(codes.PermissionDenied, strings.Repeat("private-box", 1000))
					}
					if len(attempts) > 1 && outcome != "deadline" {
						return nil
					}
					if outcome == "conflict" {
						return status.Error(codes.Aborted, "operation in progress")
					}
					return status.Error(codes.Unavailable, "provider unavailable")
				})
				registerSandboxCleanup(env, runtime)
				conversations := 0
				env.RegisterActivityWithOptions(func(context.Context, string, string) error { conversations++; return nil }, activity.RegisterOptions{Name: "CancelRequests"})
				if outcome == "deadline" {
					// The SDK unit environment caps unlimited policies at ten attempts.
					// Slow attempts reach the real total budget before that test-only cap.
					a := &SandboxCleanupActivities{Runtime: runtime}
					env.OnActivity("DeleteSandbox", mock.Anything, "item-1", "box").After(20 * time.Second).Return(a.Delete)
				}
				var completed updateResult
				env.RegisterDelayedCallback(func() { env.UpdateWorkflow("request_sandbox", "request", &updateResult{}, caller()) }, time.Second)
				env.RegisterDelayedCallback(func() {
					if closure == "complete" {
						env.UpdateWorkflow("complete_work_item", "close", &completed, workitems.CompleteRequest{Summary: "Delivered"}, caller())
					} else {
						env.UpdateWorkflow("request_cancellation", "close", &updateResult{})
					}
				}, 3*time.Second)
				env.ExecuteWorkflow(WorkItemWorkflow, sandboxInput())
				if closure == "complete" {
					require.NoError(t, env.GetWorkflowError())
					require.NoError(t, completed.err)
				} else {
					require.True(t, temporal.IsCanceledError(env.GetWorkflowError()))
					require.Equal(t, 1, conversations)
				}
				value, err := env.QueryWorkflow("work_item")
				require.NoError(t, err)
				var item workitems.WorkItem
				require.NoError(t, value.Get(&item))
				require.NotEmpty(t, attempts)
				for _, info := range attempts {
					require.Equal(t, attempts[0].ActivityID, info.ActivityID, "retries share one recorded schedule")
					require.Equal(t, 120*time.Second, info.ScheduleToCloseTimeout)
					require.Equal(t, 30*time.Second, info.StartToCloseTimeout)
				}
				if outcome == "permanent" || outcome == "deadline" {
					require.Equal(t, "error", item.Sandbox.Status)
					require.NotEmpty(t, item.Sandbox.Error)
					require.LessOrEqual(t, len(item.Sandbox.Error), 4096)
					require.NotContains(t, item.Sandbox.Error, "private-box")
				} else {
					require.Len(t, attempts, 2)
					require.Equal(t, "deleted", item.Sandbox.Status)
				}
				if outcome == "permanent" {
					require.Len(t, attempts, 1)
				}
				if outcome == "deadline" {
					require.Greater(t, len(attempts), 2)
					require.LessOrEqual(t, env.Now().Sub(start.Add(3*time.Second)), 120*time.Second)
					require.GreaterOrEqual(t, env.Now().Sub(start.Add(3*time.Second)), 110*time.Second)
				}
				if closure == "complete" {
					require.Equal(t, "completed", item.Status)
					require.Equal(t, "Delivered", item.Completion.Summary)
				} else {
					require.Equal(t, "canceled", item.Status)
					require.Nil(t, item.Completion)
				}
			})
		}
	}
}

func TestClosureDrainsActiveCloneBeforeDeletion(t *testing.T) {
	env := sandboxTestEnv()
	env.SetStartTime(time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC))
	settled := false
	env.RegisterActivityWithOptions(func(context.Context, string, workitems.Repository) (string, error) {
		settled = true
		return "late-clone", nil
	}, activity.RegisterOptions{Name: "StartSandboxClone"})
	env.SetOnActivityStartedListener(func(info *activity.Info, _ context.Context, _ converter.EncodedValues) {
		if info.ActivityType.Name == "StartSandboxClone" {
			env.UpdateWorkflow("complete_work_item", "close", &updateResult{}, workitems.CompleteRequest{Summary: "Done"}, caller())
		}
	})
	env.OnActivity("ObserveSandboxClone", mock.Anything, mock.Anything, mock.Anything).Never()
	env.OnActivity("NotifySandboxOutcome", mock.Anything, mock.Anything).Never()
	env.OnActivity("DeleteSandbox", mock.Anything, "item-1", "box").Return(func(context.Context, string, string) error {
		require.True(t, settled, "deletion must follow clone-start settlement")
		return nil
	}).Once()
	env.RegisterDelayedCallback(func() { env.UpdateWorkflow("request_sandbox", "request", &updateResult{}, caller()) }, time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, sandboxInput())
	require.NoError(t, env.GetWorkflowError())
	var item workitems.WorkItem
	require.NoError(t, env.GetWorkflowResult(&item))
	require.Equal(t, "deleted", item.Sandbox.Status)
	env.AssertExpectations(t)
}

func TestCompletedOutcomeSurvivesCancellationDuringDeletion(t *testing.T) {
	env := sandboxTestEnv()
	env.SetStartTime(time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC))
	env.OnActivity("DeleteSandbox", mock.Anything, "item-1", "box").After(10 * time.Second).Return(nil).Once()
	env.RegisterDelayedCallback(func() { env.UpdateWorkflow("request_sandbox", "request", &updateResult{}, caller()) }, time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("complete_work_item", "close", &updateResult{}, workitems.CompleteRequest{Summary: "Done"}, caller())
	}, 3*time.Second)
	env.RegisterDelayedCallback(func() { env.CancelWorkflow() }, 4*time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, sandboxInput())
	require.NoError(t, env.GetWorkflowError())
	var item workitems.WorkItem
	require.NoError(t, env.GetWorkflowResult(&item))
	require.Equal(t, "completed", item.Status)
	require.Equal(t, "Done", item.Completion.Summary)
	require.Equal(t, "deleted", item.Sandbox.Status)
	env.AssertExpectations(t)
}

func TestLatePreparationCannotRestoreStateDuringDeletion(t *testing.T) {
	for _, step := range []string{"create", "clone", "observe"} {
		for _, failed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/failed=%t", step, failed), func(t *testing.T) {
				env := sandboxTestEnv()
				start := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
				env.SetStartTime(start)
				var resultErr error
				if failed {
					resultErr = temporal.NewNonRetryableApplicationError("preparation failed", "failed", nil)
				}
				switch step {
				case "create":
					env.OnActivity("CreateSandbox", mock.Anything, mock.Anything).After(3*time.Second).
						Return(sandboxes.RuntimeSandbox{ID: "late-box", State: "ready", ExpiresAt: start.Add(time.Hour)}, resultErr).Once()
				case "clone":
					env.OnActivity("StartSandboxClone", mock.Anything, mock.Anything, mock.Anything).
						After(3*time.Second).Return("late-clone", resultErr).Once()
				case "observe":
					env.OnActivity("ObserveSandboxClone", mock.Anything, mock.Anything, mock.Anything).
						After(3 * time.Second).Return(resultErr).Once()
				}
				env.OnActivity("NotifySandboxOutcome", mock.Anything, mock.Anything).Never()
				env.OnActivity("DeleteSandbox", mock.Anything, mock.Anything, mock.Anything).
					After(10 * time.Second).Return(nil).Maybe()
				observedDeleting := false
				env.RegisterDelayedCallback(func() {
					env.UpdateWorkflow("request_sandbox", "request", &updateResult{}, caller())
				}, time.Second)
				env.RegisterDelayedCallback(func() {
					env.UpdateWorkflow("complete_work_item", "close", &updateResult{}, workitems.CompleteRequest{Summary: "Done"}, caller())
				}, 2*time.Second)
				env.RegisterDelayedCallback(func() {
					value, err := env.QueryWorkflow("work_item")
					require.NoError(t, err)
					var item workitems.WorkItem
					require.NoError(t, value.Get(&item))
					if step == "create" && failed {
						require.Equal(t, "error", item.Sandbox.Status)
						require.Contains(t, item.Sandbox.Error, "no identity")
						return
					}
					require.Equal(t, "deleting", item.Sandbox.Status)
					require.Empty(t, item.Sandbox.Error)
					observedDeleting = true
				}, 5*time.Second)
				env.ExecuteWorkflow(WorkItemWorkflow, sandboxInput())
				require.NoError(t, env.GetWorkflowError())
				var item workitems.WorkItem
				require.NoError(t, env.GetWorkflowResult(&item))
				if step == "create" && failed {
					require.Equal(t, "error", item.Sandbox.Status)
					require.Contains(t, item.Sandbox.Error, "no identity")
				} else {
					require.True(t, observedDeleting, "observe state after preparation settles, before deletion finishes")
					require.Equal(t, "deleted", item.Sandbox.Status)
				}
				env.AssertExpectations(t)
			})
		}
	}
}
