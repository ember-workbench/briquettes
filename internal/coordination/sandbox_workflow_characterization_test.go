package coordination

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/sandboxes"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

func TestSandboxPreparationPublicFailures(t *testing.T) {
	for _, tc := range []struct {
		name, message string
	}{
		{"creation", "Sandbox creation did not finish successfully."},
		{"empty identity", "Sandbox creation did not finish successfully."},
		{"failed runtime", "Sandbox creation did not finish successfully."},
		{"expired runtime", "Sandbox creation did not finish successfully."},
		{"clone start", "Repository clone start was not confirmed; it may have started. It will not be started again automatically."},
		{"observation", "Repository clone did not finish successfully or could not be observed. It was not restarted."},
		{"expired preparation", "Sandbox expired before repository preparation completed."},
		{"expired notice", "Sandbox expired before its readiness message could be delivered."},
		{"deadline", "Sandbox creation did not finish successfully."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := sandboxTestEnv()
			start := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
			env.SetStartTime(start)
			box := sandboxes.RuntimeSandbox{ID: "box", State: "ready", ExpiresAt: start.Add(time.Hour)}
			failed := temporal.NewNonRetryableApplicationError("private diagnostic", "fake", nil)
			switch tc.name {
			case "creation":
				env.OnActivity("CreateSandbox", mock.Anything, mock.Anything).Return(box, failed).Once()
			case "empty identity":
				box.ID = ""
			case "failed runtime":
				box.State = "failed"
			case "expired runtime":
				box.ExpiresAt = start.Add(time.Second)
			case "clone start":
				env.OnActivity("StartSandboxClone", mock.Anything, mock.Anything, mock.Anything).Return("", failed).Once()
			case "observation":
				env.OnActivity("ObserveSandboxClone", mock.Anything, mock.Anything, mock.Anything).Return(failed).Once()
			case "expired preparation":
				box.ExpiresAt = start.Add(3 * time.Second)
				env.OnActivity("ObserveSandboxClone", mock.Anything, mock.Anything, mock.Anything).After(2 * time.Second).Return(nil).Once()
			case "expired notice":
				box.ExpiresAt = start.Add(2 * time.Second)
				env.OnActivity("NotifySandboxOutcome", mock.Anything, mock.Anything).
					Return(kagent.TaskRef{}, temporal.NewApplicationError("busy", "ConversationNotAccepted")).Once()
				env.OnActivity("NotifySandboxOutcome", mock.Anything, mock.Anything).
					Return(kagent.TaskRef{TaskID: "notice", SessionID: caller().SessionID}, nil).Once()
			case "deadline":
				box.State = "preparing"
			}
			if tc.name != "creation" {
				env.OnActivity("CreateSandbox", mock.Anything, mock.Anything).Return(box, nil)
			}
			observeAt := 5 * time.Second
			if tc.name == "deadline" {
				observeAt = 602 * time.Second
			}
			var repeated updateResult
			env.RegisterDelayedCallback(func() {
				env.UpdateWorkflow("request_sandbox", "request", &updateResult{}, caller())
			}, time.Second)
			env.RegisterDelayedCallback(func() {
				value, err := env.QueryWorkflow("work_item")
				require.NoError(t, err)
				var item workitems.WorkItem
				require.NoError(t, value.Get(&item))
				require.Equal(t, "error", item.Sandbox.Status)
				require.Equal(t, tc.message, item.Sandbox.Error)
				if tc.name == "creation" {
					require.Nil(t, item.Sandbox.ExpiresAt, "failed result must not newly record partial metadata")
				} else {
					require.Equal(t, box.ExpiresAt, *item.Sandbox.ExpiresAt)
				}
				env.UpdateWorkflow("request_sandbox", "repeat", &repeated, caller())
			}, observeAt)
			env.RegisterDelayedCallback(func() {
				require.NoError(t, repeated.err)
				require.Equal(t, sandboxes.RequestResponse{Status: "error", Error: tc.message}, repeated.value)
				env.UpdateWorkflow("complete_work_item", "done", &updateResult{}, workitems.CompleteRequest{Summary: "Done"}, caller())
			}, observeAt+time.Second)
			env.ExecuteWorkflow(WorkItemWorkflow, sandboxInput())
			require.NoError(t, env.GetWorkflowError())
			env.AssertExpectations(t)
		})
	}
}

func TestSandboxAdmissionPrecedenceAndSeededSummary(t *testing.T) {
	for _, tc := range []struct {
		name, status, message                  string
		otherOwner, closed, cancel, noTemplate bool
	}{
		{name: "owner first", otherOwner: true, closed: true, noTemplate: true, message: "work item belongs to another foreman conversation: invalid request"},
		{name: "closed before template", closed: true, noTemplate: true, message: "work item is not open"},
		{name: "intent before template", cancel: true, noTemplate: true, message: "work item is not open"},
		{name: "template before summary", status: "prepared", noTemplate: true, message: "repository has no sandbox template"},
		{name: "empty"},
		{name: "unknown", status: "future-status"},
		{name: "failed", status: "error"},
		{name: "deleted", status: "deleted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := sandboxTestEnv()
			input := sandboxInput()
			input.Item.Sandbox = &workitems.Sandbox{Status: tc.status, Error: "seed error"}
			if tc.noTemplate {
				input.SandboxTemplate = nil
			}
			if tc.closed {
				input.Item.Status = "completed"
			}
			if tc.cancel {
				input.Item.CancellationRequested = true
			}
			env.OnActivity("CreateSandbox", mock.Anything, mock.Anything).Never()
			checked := false
			// Isolate admission so seeded closed/intent inputs remain queryable.
			env.RegisterDelayedCallback(func() {
				who := caller()
				if tc.otherOwner {
					who.ActorID = "other"
				}
				requested := &updateResult{}
				env.UpdateWorkflow("request_sandbox", "request", requested, who)
				env.RegisterDelayedCallback(func() {
					if tc.message != "" {
						require.Error(t, requested.err)
						var applicationError *temporal.ApplicationError
						require.ErrorAs(t, requested.err, &applicationError)
						require.Equal(t, tc.message, applicationError.Message())
					} else {
						require.NoError(t, requested.err)
						require.Equal(t, sandboxes.RequestResponse{Status: tc.status, Error: "seed error"}, requested.value)
					}
					checked = true
				}, time.Millisecond)
			}, time.Millisecond)
			env.ExecuteWorkflow(func(ctx workflow.Context) error {
				if _, err := registerSandbox(ctx, &input.Item, input.SandboxTemplate); err != nil {
					return err
				}
				return workflow.Sleep(ctx, time.Second)
			})
			require.NoError(t, env.GetWorkflowError())
			require.True(t, checked)
			env.AssertExpectations(t)
		})
	}
}

func TestSandboxCleanupSeededStates(t *testing.T) {
	for _, incoming := range []string{"absent", "preparing", "prepared", "error", "deleting", "deleted", "", "unknown"} {
		for _, outcome := range []string{"deleted", "missing identity", "failed"} {
			t.Run(fmt.Sprintf("%s/%s", incoming, outcome), func(t *testing.T) {
				env := sandboxTestEnv()
				expires := time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)
				item := openItem()
				if incoming != "absent" {
					item.Sandbox = &workitems.Sandbox{Status: incoming, Error: "seed error", ExpiresAt: &expires}
				}
				calls := 0
				env.OnActivity("DeleteSandbox", mock.Anything, mock.Anything, mock.Anything).Return(func(context.Context, string, string) error {
					calls++
					if outcome == "failed" {
						return temporal.NewNonRetryableApplicationError("private failure", "fake", nil)
					}
					return nil
				})
				env.ExecuteWorkflow(func(ctx workflow.Context) (workitems.WorkItem, error) {
					state := &sandboxPreparation{ID: "box"}
					if outcome == "missing identity" {
						state.ID = ""
					}
					cleanupSandbox(ctx, &item, state)
					return item, nil
				})
				require.NoError(t, env.GetWorkflowError())
				var retained workitems.WorkItem
				require.NoError(t, env.GetWorkflowResult(&retained))
				if incoming == "absent" {
					require.Nil(t, retained.Sandbox)
					require.Zero(t, calls)
					return
				}
				require.Equal(t, expires, *retained.Sandbox.ExpiresAt)
				if incoming == "deleted" {
					require.Equal(t, "deleted", retained.Sandbox.Status)
					require.Equal(t, "seed error", retained.Sandbox.Error)
					require.Zero(t, calls)
					return
				}
				switch outcome {
				case "missing identity":
					require.Equal(t, "error", retained.Sandbox.Status)
					require.Equal(t, "Sandbox creation returned no identity; deletion was not attempted. Recorded expiration still applies.", retained.Sandbox.Error)
					require.Zero(t, calls)
				case "failed":
					require.Equal(t, "error", retained.Sandbox.Status)
					require.Equal(t, "Sandbox deletion could not be confirmed within the cleanup policy. Recorded expiration still applies.", retained.Sandbox.Error)
					require.Equal(t, 1, calls)
				default:
					require.Equal(t, "deleted", retained.Sandbox.Status)
					wantError := "seed error"
					if incoming == "preparing" || incoming == "prepared" || incoming == "error" {
						wantError = ""
					}
					require.Equal(t, wantError, retained.Sandbox.Error)
					require.Equal(t, 1, calls)
				}
			})
		}
	}
}

func TestSandboxPreparationSeededSummary(t *testing.T) {
	for _, status := range []string{"preparing", "prepared", "error", "deleting", "deleted", "", "unknown"} {
		t.Run(status, func(t *testing.T) {
			env := sandboxTestEnv()
			start := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
			env.SetStartTime(start)
			input := sandboxInput()
			input.Item.Sandbox = &workitems.Sandbox{Status: status, Error: "seed error"}
			if status != "preparing" {
				env.OnActivity("NotifySandboxOutcome", mock.Anything, mock.Anything).Never()
			}
			env.ExecuteWorkflow(func(ctx workflow.Context) (workitems.WorkItem, error) {
				prepareSandbox(ctx, ctx, &input.Item, input.SandboxTemplate, &sandboxPreparation{})
				return input.Item, nil
			})
			require.NoError(t, env.GetWorkflowError())
			var item workitems.WorkItem
			require.NoError(t, env.GetWorkflowResult(&item))
			wantStatus := status
			if status == "preparing" {
				wantStatus = "prepared"
			}
			require.Equal(t, wantStatus, item.Sandbox.Status)
			require.Equal(t, "seed error", item.Sandbox.Error)
			require.Equal(t, start.Add(8*time.Hour), *item.Sandbox.ExpiresAt)
			env.AssertExpectations(t)
		})
	}
}

func TestSandboxClosurePreservesExceptionalSummary(t *testing.T) {
	for _, status := range []string{"absent", "preparing", "prepared", "error", "deleting", "deleted", "", "unknown"} {
		t.Run(status, func(t *testing.T) {
			item := openItem()
			expires := time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)
			if status != "absent" {
				item.Sandbox = &workitems.Sandbox{Status: status, Error: "seed error", ExpiresAt: &expires}
			}
			markSandboxDeleting(&item)
			markSandboxDeleting(&item)
			if status == "absent" {
				require.Nil(t, item.Sandbox)
				return
			}
			wantStatus, wantError := status, "seed error"
			if status == "preparing" || status == "prepared" || status == "error" {
				wantStatus, wantError = "deleting", ""
			}
			require.Equal(t, wantStatus, item.Sandbox.Status)
			require.Equal(t, wantError, item.Sandbox.Error)
			require.Same(t, &expires, item.Sandbox.ExpiresAt)
		})
	}
}
