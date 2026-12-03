package coordination

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/experts"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

func TestWorkflowCancellationStopsRequestsInAllConversations(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "provider failure"}[fail], func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			item := openItem()
			item.Experts = map[string]workitems.ExpertSession{"spec": {SessionID: "expert-session"}, "review": {SessionID: "other-session"}, "duplicate": {SessionID: "expert-session"}, "not-started": {}}
			var mu sync.Mutex
			attempts := map[string]int{}
			env.RegisterActivityWithOptions(func(ctx context.Context, id, session string) error {
				require.NoError(t, ctx.Err())
				require.Equal(t, "item-1", id)
				mu.Lock()
				attempts[session]++
				mu.Unlock()
				if fail && session == "expert-session" {
					return temporal.NewApplicationError("unavailable", "ProviderUnavailable")
				}
				return nil
			}, activity.RegisterOptions{Name: "CancelRequests"})
			env.RegisterDelayedCallback(func() { env.CancelWorkflow() }, time.Second)
			env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: item})
			require.True(t, temporal.IsCanceledError(env.GetWorkflowError()))
			assertCanceledItem(t, env)
			expected := map[string]int{caller().SessionID: 1, "expert-session": 1, "other-session": 1}
			if fail {
				expected["expert-session"] = 3
			}
			require.Equal(t, expected, attempts)
		})
	}
}

func TestCancellationDuringDispatchSettlesSendAndStopsQueuedRequest(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	registerExpertCreation(env)
	sends := 0
	accepted := false
	env.RegisterActivityWithOptions(func(context.Context, kagent.SendRequest) (kagent.TaskRef, error) {
		sends++
		accepted = true
		return kagent.TaskRef{TaskID: "accepted-during-cancel", SessionID: "spec-session"}, nil
	}, activity.RegisterOptions{Name: "Send"})
	env.SetOnActivityStartedListener(func(info *activity.Info, _ context.Context, _ converter.EncodedValues) {
		if info.ActivityType.Name == "Send" {
			env.CancelWorkflow()
		}
	})
	var mu sync.Mutex
	canceled := map[string]bool{}
	env.RegisterActivityWithOptions(func(_ context.Context, _, session string) error {
		require.True(t, accepted, "sends must settle before listing tasks")
		mu.Lock()
		canceled[session] = true
		mu.Unlock()
		return nil
	}, activity.RegisterOptions{Name: "CancelRequests"})
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("send_expert_message", "one", &updateResult{}, experts.Spec, experts.MessageRequest{Message: "First"}, caller(), "first")
		env.UpdateWorkflow("send_expert_message", "two", &updateResult{}, experts.Spec, experts.MessageRequest{Message: "Queued"}, caller(), "second")
	}, time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem(), Experts: map[experts.Role]config.AgentRef{experts.Spec: {Namespace: "team", Name: "spec"}}})
	require.True(t, temporal.IsCanceledError(env.GetWorkflowError()))
	require.Equal(t, 1, sends)
	require.Equal(t, map[string]bool{caller().SessionID: true, "spec-session": true}, canceled)
	value, err := env.QueryWorkflow("expert_response", experts.Spec, "second")
	require.NoError(t, err)
	var outcome expertResponse
	require.NoError(t, value.Get(&outcome))
	require.Equal(t, "canceled", outcome.Status)
}

func TestCancellationWithoutExpertsRetainsCanceledItem(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	count := 0
	env.RegisterActivityWithOptions(func(_ context.Context, _, session string) error {
		count++
		require.Equal(t, caller().SessionID, session)
		return nil
	}, activity.RegisterOptions{Name: "CancelRequests"})
	env.RegisterDelayedCallback(func() { env.CancelWorkflow() }, time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem()})
	require.True(t, temporal.IsCanceledError(env.GetWorkflowError()))
	require.Equal(t, 1, count)
	assertCanceledItem(t, env)
}

func TestCancellationDuringForemanNoticeWaitsForAcceptance(t *testing.T) {
	for _, noticeType := range []string{"DeliverResponseNotice", "NotifySandboxOutcome"} {
		t.Run(noticeType, func(t *testing.T) {
			env := sandboxTestEnv()
			env.SetStartTime(time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC))
			registerExpertCreation(env)
			env.RegisterActivityWithOptions(func(context.Context, kagent.SendRequest) (kagent.TaskRef, error) {
				return kagent.TaskRef{TaskID: "expert-task", SessionID: "spec-session"}, nil
			}, activity.RegisterOptions{Name: "Send"})
			accepted := false
			env.RegisterActivityWithOptions(func(context.Context, kagent.ConversationNotice) (kagent.TaskRef, error) {
				accepted = true
				return kagent.TaskRef{TaskID: "foreman-turn", SessionID: caller().SessionID}, nil
			}, activity.RegisterOptions{Name: noticeType})
			env.SetOnActivityStartedListener(func(info *activity.Info, _ context.Context, _ converter.EncodedValues) {
				if info.ActivityType.Name == noticeType {
					env.CancelWorkflow()
				}
			})
			env.RegisterActivityWithOptions(func(context.Context, string, string) error {
				require.True(t, accepted, "notice acceptance must settle before session sweep")
				return nil
			}, activity.RegisterOptions{Name: "CancelRequests"})
			env.RegisterDelayedCallback(func() {
				if noticeType == "NotifySandboxOutcome" {
					env.UpdateWorkflow("request_sandbox", "sandbox", &updateResult{}, caller())
				} else {
					env.UpdateWorkflow("send_expert_message", "send", &updateResult{}, experts.Spec, experts.MessageRequest{Message: "Go"}, caller(), "request")
					env.SignalWorkflow("expert_response_ready", ResponseReady{RequestID: "request", ProviderTaskID: "expert-task", SessionID: "spec-session"})
				}
			}, time.Second)
			input := sandboxInput()
			input.Experts = map[experts.Role]config.AgentRef{experts.Spec: {Namespace: "team", Name: "spec"}}
			env.ExecuteWorkflow(WorkItemWorkflow, input)
			require.True(t, temporal.IsCanceledError(env.GetWorkflowError()))
			assertCanceledItem(t, env)
		})
	}
}

func assertCanceledItem(t *testing.T, env *testsuite.TestWorkflowEnvironment) {
	t.Helper()
	value, err := env.QueryWorkflow("work_item")
	require.NoError(t, err)
	var item workitems.WorkItem
	require.NoError(t, value.Get(&item))
	require.Equal(t, "canceled", item.Status)
	require.Nil(t, item.Completion)
}

func TestCancellationIntentIsRetainedAndRunsExistingCleanup(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	var update updateResult
	cleaned := false
	env.RegisterActivityWithOptions(func(context.Context, string, string) error { cleaned = true; return nil }, activity.RegisterOptions{Name: "CancelRequests"})
	env.RegisterDelayedCallback(func() { env.UpdateWorkflow("request_cancellation", "cancel-1", &update) }, time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem()})
	require.NoError(t, update.err)
	require.NoError(t, update.rejected)
	require.True(t, update.value.(workitems.WorkItem).CancellationRequested)
	require.True(t, temporal.IsCanceledError(env.GetWorkflowError()))
	require.True(t, cleaned)
	value, err := env.QueryWorkflow("work_item")
	require.NoError(t, err)
	var retained workitems.WorkItem
	require.NoError(t, value.Get(&retained))
	require.True(t, retained.CancellationRequested)
	require.Equal(t, "canceled", retained.Status)
}
