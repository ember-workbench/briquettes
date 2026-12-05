package coordination

import (
	"context"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/temporal"

	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

type notificationRemote struct {
	Remote
	send func(context.Context, kagent.ConversationNotice) (kagent.TaskRef, error)
}

func (r notificationRemote) NotifyConversation(ctx context.Context, n kagent.ConversationNotice) (kagent.TaskRef, error) {
	return r.send(ctx, n)
}

func TestSandboxNoticeRetriesResourceConflictPastTwoMinutes(t *testing.T) {
	env := sandboxTestEnv()
	env.SetStartTime(time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC))
	var notices []kagent.ConversationNotice
	var attempts []time.Time
	delivered := false
	a := SandboxActivities{Remote: notificationRemote{send: func(_ context.Context, n kagent.ConversationNotice) (kagent.TaskRef, error) {
		notices = append(notices, n)
		attempts = append(attempts, env.Now())
		if env.Now().Before(time.Date(2026, 11, 21, 12, 3, 0, 0, time.UTC)) {
			return kagent.TaskRef{}, a2a.NewError(a2a.ErrUnsupportedOperation, "resource conflict")
		}
		delivered = true
		return kagent.TaskRef{TaskID: "notice", SessionID: n.SessionID}, nil
	}}}
	env.OnActivity("NotifySandboxOutcome", mock.Anything, mock.Anything).Return(a.Notify)
	var requested, done updateResult
	env.RegisterDelayedCallback(func() { env.UpdateWorkflow(requestSandboxUpdate, "request", &requested, caller()) }, time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow(completeWorkItemUpdate, "done", &done, workitems.CompleteRequest{Summary: "Done"}, caller())
	}, 4*time.Minute)
	env.ExecuteWorkflow(WorkItemWorkflow, sandboxInput())
	require.NoError(t, env.GetWorkflowError())
	require.Greater(t, len(notices), 1)
	require.True(t, delivered)
	var item workitems.WorkItem
	require.NoError(t, env.GetWorkflowResult(&item))
	require.Equal(t, "deleted", item.Sandbox.Status)
	for _, n := range notices {
		require.Equal(t, notices[0], n)
	}
	for i, seconds := range []int{1, 2, 4, 8, 16, 30, 30} {
		require.Equal(t, time.Duration(seconds)*time.Second, attempts[i+1].Sub(attempts[i]))
	}
	// A successful notice ends retries before work-item completion.
	require.Less(t, len(notices), 240)
}

func TestSandboxBusyClassification(t *testing.T) {
	a := SandboxActivities{Remote: notificationRemote{send: func(context.Context, kagent.ConversationNotice) (kagent.TaskRef, error) {
		return kagent.TaskRef{}, a2a.NewError(a2a.ErrUnsupportedOperation, "resource conflict")
	}}}
	_, err := a.Notify(context.Background(), kagent.ConversationNotice{})
	var app *temporal.ApplicationError
	require.ErrorAs(t, err, &app)
	require.Equal(t, conversationNotAccepted, app.Type())
}

func TestCompletionCancelsSandboxNoticeBackoff(t *testing.T) {
	env := sandboxTestEnv()
	env.SetStartTime(time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC))
	attempts := 0
	env.OnActivity("NotifySandboxOutcome", mock.Anything, mock.Anything).Return(func(context.Context, kagent.ConversationNotice) (kagent.TaskRef, error) {
		attempts++
		return kagent.TaskRef{}, temporal.NewApplicationError("busy", conversationNotAccepted)
	})
	var requested, done updateResult
	env.RegisterDelayedCallback(func() { env.UpdateWorkflow(requestSandboxUpdate, "request", &requested, caller()) }, time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow(completeWorkItemUpdate, "done", &done, workitems.CompleteRequest{Summary: "Done"}, caller())
	}, 2500*time.Millisecond)
	env.ExecuteWorkflow(WorkItemWorkflow, sandboxInput())
	require.NoError(t, env.GetWorkflowError())
	require.NoError(t, done.err)
	require.Equal(t, 2, attempts)
	require.Equal(t, time.Date(2026, 11, 21, 12, 0, 2, 500000000, time.UTC), env.Now().UTC())
}

func TestSandboxNoticeRetriesActivityTimeout(t *testing.T) {
	env := sandboxTestEnv()
	env.SetStartTime(time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC))
	env.OnActivity("NotifySandboxOutcome", mock.Anything, mock.Anything).Return(kagent.TaskRef{}, temporal.NewTimeoutError(enumspb.TIMEOUT_TYPE_START_TO_CLOSE, nil)).Once()
	env.OnActivity("NotifySandboxOutcome", mock.Anything, mock.Anything).Return(kagent.TaskRef{TaskID: "notice", SessionID: caller().SessionID}, nil).Once()
	var requested, done updateResult
	env.RegisterDelayedCallback(func() { env.UpdateWorkflow(requestSandboxUpdate, "request", &requested, caller()) }, time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow(completeWorkItemUpdate, "done", &done, workitems.CompleteRequest{Summary: "Done"}, caller())
	}, 5*time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, sandboxInput())
	require.NoError(t, env.GetWorkflowError())
	env.AssertExpectations(t)
}
