package coordination

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/experts"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

func caller() workitems.Attribution {
	return workitems.Attribution{ActorName: "session-8ea51fb9-ef91-44f3-b27e-617266c69a5d", ActorID: "uid", SessionID: "8ea51fb9-ef91-44f3-b27e-617266c69a5d"}
}
func openItem() workitems.WorkItem {
	return workitems.WorkItem{ID: "item-1", Title: "Task", Description: "Details", Repository: workitems.Repository{Name: "demo", URL: "https://github.com/example/demo.git", BaseBranch: "main"}, Status: "open", Caller: caller(), Foreman: workitems.Foreman{ActorID: caller().ActorID, SessionID: caller().SessionID}, Experts: map[string]workitems.ExpertSession{}}
}

type updateResult struct {
	rejected error
	err      error
	value    any
}

func (u *updateResult) Accept()                       {}
func (u *updateResult) Reject(err error)              { u.rejected = err }
func (u *updateResult) Complete(value any, err error) { u.value = value; u.err = err }

func TestWorkItemMessagesReuseSessionAndRecordBeforeReturning(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	registerExpertCreation(env)
	var requests []kagent.SendRequest
	env.RegisterActivityWithOptions(func(_ context.Context, r kagent.SendRequest) (kagent.TaskRef, error) {
		requests = append(requests, r)
		id := "task-1"
		if len(requests) == 2 {
			id = "task-2"
		}
		return kagent.TaskRef{TaskID: id, SessionID: "spec-session"}, nil
	}, activity.RegisterOptions{Name: "Send"})
	var first, second, done updateResult
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("send_expert_message", "one", &first, experts.MessageRequest{ExpertID: "spec", Message: "First question"}, caller(), "message-1")
	}, time.Second)
	env.RegisterDelayedCallback(func() {
		require.NoError(t, first.err)
		require.Equal(t, experts.MessageResponse{TaskID: "message-1"}, first.value)
		v, err := env.QueryWorkflow("work_item")
		require.NoError(t, err)
		var item workitems.WorkItem
		require.NoError(t, v.Get(&item))
		require.Equal(t, "spec-session", item.Experts["spec"].SessionID)
		require.Equal(t, "message-1", item.Experts["spec"].Tasks[0].TaskID)
		env.UpdateWorkflow("send_expert_message", "two", &second, experts.MessageRequest{ExpertID: "spec", Message: "Follow up"}, caller(), "message-2")
	}, 2*time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{Summary: "Finished"}, caller())
	}, 3*time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem(), Experts: map[experts.Role]config.AgentRef{experts.Spec: {Namespace: "briquettes", Name: "spec"}}})
	require.NoError(t, env.GetWorkflowError())
	require.NoError(t, second.err)
	require.NoError(t, done.err)
	require.Len(t, requests, 2)
	require.Equal(t, "spec-session", requests[0].SessionID)
	require.Equal(t, "spec-session", requests[1].SessionID)
	require.Equal(t, "First question", requests[0].Message)
	require.Equal(t, "Follow up", requests[1].Message)
	var item workitems.WorkItem
	require.NoError(t, env.GetWorkflowResult(&item))
	require.Len(t, item.Experts["spec"].Tasks, 2)
	require.Equal(t, "completed", item.Status)
	require.Equal(t, "Finished", item.Completion.Summary)
}

func TestWorkItemRejectsInvalidCompletion(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	registerExpertCreation(env)
	var bad, done updateResult
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("complete_work_item", "bad", &bad, workitems.CompleteRequest{Summary: " "}, caller())
	}, time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{Summary: "Done"}, caller())
	}, 2*time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem(), Experts: map[experts.Role]config.AgentRef{experts.Spec: {Namespace: "briquettes", Name: "spec"}}})
	require.NoError(t, env.GetWorkflowError())
	require.Error(t, bad.err)
}

func TestWorkItemRejectsAmbiguousExpertID(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	registerExpertCreation(env)
	var send, complete updateResult
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("send_expert_message", "send", &send, experts.MessageRequest{ExpertID: "shared", Message: "Hello"}, caller(), "task")
	}, time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("complete_work_item", "complete", &complete, workitems.CompleteRequest{Summary: "Finished"}, caller())
	}, 2*time.Second)
	shared := config.AgentRef{Namespace: "briquettes", Name: "shared"}
	env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem(), Experts: map[experts.Role]config.AgentRef{
		experts.Spec: shared, experts.Review: shared,
	}})
	require.NoError(t, env.GetWorkflowError())
	require.ErrorContains(t, send.err, "expert_id must match exactly one expert")
	require.NoError(t, complete.err)
	var item workitems.WorkItem
	require.NoError(t, env.GetWorkflowResult(&item))
	require.Empty(t, item.Experts)
}

func TestQueuedRequestsReturnBeforeDispatchAndReuseSession(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	registerExpertCreation(env)
	env.RegisterActivityWithOptions(func(context.Context, kagent.SendRequest) (kagent.TaskRef, error) { return kagent.TaskRef{}, nil }, activity.RegisterOptions{Name: "Send"})
	var notice kagent.ConversationNotice
	env.RegisterActivityWithOptions(func(_ context.Context, r kagent.ConversationNotice) (kagent.TaskRef, error) {
		notice = r
		return kagent.TaskRef{TaskID: "notice-task", SessionID: r.SessionID}, nil
	}, activity.RegisterOptions{Name: "DeliverResponseNotice"})
	env.OnActivity("Send", mock.Anything, mock.MatchedBy(func(r kagent.SendRequest) bool { return r.SessionID == "spec-session" && r.Message == "First" })).After(2*time.Second).Return(kagent.TaskRef{TaskID: "task-1", SessionID: "spec-session"}, nil).Once()
	env.OnActivity("Send", mock.Anything, mock.MatchedBy(func(r kagent.SendRequest) bool { return r.SessionID == "spec-session" && r.Message == "Second" })).Return(kagent.TaskRef{}, fmt.Errorf("session busy")).Once()
	var first, second, done updateResult
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("send_expert_message", "first", &first, experts.MessageRequest{ExpertID: "spec", Message: "First"}, caller(), "one")
	}, time.Second)
	env.RegisterDelayedCallback(func() {
		require.Equal(t, experts.MessageResponse{TaskID: "one"}, first.value)
		value, err := env.QueryWorkflow("expert_response", "one")
		require.NoError(t, err)
		var response expertResponse
		require.NoError(t, value.Get(&response))
		require.Equal(t, "pending", response.Status)
		require.Empty(t, response.Ref.TaskID)
		env.UpdateWorkflow("send_expert_message", "second", &second, experts.MessageRequest{ExpertID: "spec", Message: "Second"}, caller(), "two")
	}, 1500*time.Millisecond)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{Summary: "Done"}, caller())
	}, 5*time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem(), Experts: map[experts.Role]config.AgentRef{experts.Spec: {Namespace: "briquettes", Name: "spec"}}})
	require.NoError(t, env.GetWorkflowError())
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	require.Equal(t, experts.MessageResponse{TaskID: "two"}, second.value)
	require.Contains(t, notice.Message, `task_id "two" could not be confirmed`)
	require.NotContains(t, notice.Message, "session busy")
	value, err := env.QueryWorkflow("expert_response", "two")
	require.NoError(t, err)
	var response expertResponse
	require.NoError(t, value.Get(&response))
	require.Equal(t, "dispatch_unconfirmed", response.Status)
	var item workitems.WorkItem
	require.NoError(t, env.GetWorkflowResult(&item))
	require.Len(t, item.Experts["spec"].Tasks, 2)
	env.AssertExpectations(t)
}

func TestAllExpertsKeepSeparateContinuingSessions(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	registerExpertCreation(env)
	bindings := map[experts.Role]config.AgentRef{}
	for _, role := range []experts.Role{"spec", "implement", "review", "platform"} {
		bindings[role] = config.AgentRef{Namespace: "briquettes", Name: string(role)}
	}
	requests := map[string][]kagent.SendRequest{}
	env.RegisterActivityWithOptions(func(_ context.Context, r kagent.SendRequest) (kagent.TaskRef, error) {
		requests[r.Target.Name] = append(requests[r.Target.Name], r)
		return kagent.TaskRef{TaskID: fmt.Sprintf("%s-task-%d", r.Target.Name, len(requests[r.Target.Name])), SessionID: r.Target.Name + "-session"}, nil
	}, activity.RegisterOptions{Name: "Send"})
	roles := []experts.Role{"spec", "implement", "review", "platform"}
	results := make([]updateResult, len(roles)*2)
	var unknown, done updateResult
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("send_expert_message", "unknown", &unknown, experts.MessageRequest{ExpertID: "unknown", Message: "Hello"}, caller(), "unknown")
	}, time.Millisecond)
	for i := range results {
		env.RegisterDelayedCallback(func() {
			if i > 0 {
				require.NoError(t, results[i-1].err)
				require.NoError(t, results[i-1].rejected)
			}
			role := roles[i%len(roles)]
			env.UpdateWorkflow("send_expert_message", fmt.Sprint(i), &results[i], experts.MessageRequest{ExpertID: string(role), Message: fmt.Sprintf("Question %d", i)}, caller(), fmt.Sprint(i))
		}, time.Duration(i+1)*time.Second)
	}
	env.RegisterDelayedCallback(func() {
		require.Error(t, unknown.err)
		v, err := env.QueryWorkflow("work_item")
		require.NoError(t, err)
		var item workitems.WorkItem
		require.NoError(t, v.Get(&item))
		for i, role := range roles {
			session := item.Experts[string(role)]
			require.Equal(t, string(role)+"-session", session.SessionID)
			require.Len(t, session.Tasks, 2)
			require.Equal(t, fmt.Sprint(i), session.Tasks[0].TaskID)
			require.Equal(t, fmt.Sprint(i+len(roles)), session.Tasks[1].TaskID)
			v, err := env.QueryWorkflow("expert_response", fmt.Sprint(i))
			require.NoError(t, err)
			var response expertResponse
			require.NoError(t, v.Get(&response))
			require.Equal(t, string(role), response.Target.Name)
			require.Equal(t, string(role)+"-task-1", response.Ref.TaskID)
		}
		env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{Summary: "Done"}, caller())
	}, 11*time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem(), Experts: bindings})
	require.NoError(t, env.GetWorkflowError())
	for i, result := range results {
		require.NoError(t, result.err)
		require.NoError(t, result.rejected)
		require.Equal(t, experts.MessageResponse{TaskID: fmt.Sprint(i)}, result.value)
	}
	require.Len(t, requests, len(roles))
	for i, role := range roles {
		r := requests[string(role)]
		require.Len(t, r, 2)
		require.Equal(t, string(role)+"-session", r[0].SessionID)
		require.Equal(t, string(role)+"-session", r[1].SessionID)
		require.Equal(t, fmt.Sprintf("Question %d", i), r[0].Message)
		require.Equal(t, fmt.Sprintf("Question %d", i+len(roles)), r[1].Message)
	}
}

func TestWorkItemRejectsCompletionByAnotherOwner(t *testing.T) {
	for _, field := range []string{"actor", "session"} {
		t.Run(field, func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			registerExpertCreation(env)
			other := caller()
			if field == "actor" {
				other.ActorID = "other-actor"
			} else {
				other.SessionID = "other-session"
				other.ActorName = "session-other"
			}
			var denied, done updateResult
			env.RegisterDelayedCallback(func() {
				env.UpdateWorkflow("complete_work_item", "denied", &denied, workitems.CompleteRequest{Summary: "Wrong owner"}, other)
			}, time.Second)
			env.RegisterDelayedCallback(func() {
				env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{Summary: "Done"}, caller())
			}, 2*time.Second)
			env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem()})
			require.NoError(t, env.GetWorkflowError())
			require.Error(t, denied.err)
			var item workitems.WorkItem
			require.NoError(t, env.GetWorkflowResult(&item))
			require.Equal(t, "Done", item.Completion.Summary)
			require.Equal(t, caller(), item.Completion.Caller)
		})
	}
}

func TestExpertSessionIsRecordedBeforeFirstDispatch(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	registerExpertCreation(env)
	env.RegisterActivityWithOptions(func(context.Context, config.AgentRef, string) (string, error) { return "precreated", nil }, activity.RegisterOptions{Name: "CreateExpertSession"})
	env.RegisterActivityWithOptions(func(_ context.Context, r kagent.SendRequest) (kagent.TaskRef, error) {
		require.Equal(t, "precreated", r.SessionID)
		return kagent.TaskRef{SessionID: r.SessionID, TaskID: "task"}, nil
	}, activity.RegisterOptions{Name: "Send"})
	var sent, done updateResult
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("send_expert_message", "one", &sent, experts.MessageRequest{ExpertID: "spec", Message: "Go"}, caller(), "message")
	}, time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{Summary: "Done"}, caller())
	}, 2*time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem(), Experts: map[experts.Role]config.AgentRef{experts.Spec: {Namespace: "team", Name: "spec"}}})
	require.NoError(t, env.GetWorkflowError())
	require.NoError(t, sent.err)
}

func registerExpertCreation(env *testsuite.TestWorkflowEnvironment) {
	env.RegisterActivityWithOptions(func(_ context.Context, target config.AgentRef, _ string) (string, error) {
		return target.Name + "-session", nil
	}, activity.RegisterOptions{Name: "CreateExpertSession"})
}

func TestResponseReadyNoticeDeliversOnceAfterBusyForeman(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	registerExpertCreation(env)
	env.RegisterActivityWithOptions(func(context.Context, kagent.SendRequest) (kagent.TaskRef, error) {
		return kagent.TaskRef{TaskID: "task-1", SessionID: "spec-session"}, nil
	}, activity.RegisterOptions{Name: "Send"})
	// The foreman stays busy past the sandbox notice's two-minute window.
	const busyAttempts = 9
	var notices []kagent.ConversationNotice
	env.RegisterActivityWithOptions(func(_ context.Context, notice kagent.ConversationNotice) (kagent.TaskRef, error) {
		notices = append(notices, notice)
		if len(notices) <= busyAttempts {
			return kagent.TaskRef{}, temporal.NewApplicationError("active foreman", conversationNotAccepted)
		}
		return kagent.TaskRef{TaskID: "notice-task", SessionID: notice.SessionID}, nil
	}, activity.RegisterOptions{Name: "DeliverResponseNotice"})
	var sent, done updateResult
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("send_expert_message", "send", &sent, experts.MessageRequest{ExpertID: "spec", Message: "Question"}, caller(), "message-1")
		event := ResponseReady{TaskID: "message-1", ProviderTaskID: "task-1", SessionID: "spec-session"}
		env.SignalWorkflow("expert_response_ready", ResponseReady{TaskID: event.TaskID, ProviderTaskID: "different-task", SessionID: event.SessionID})
		env.SignalWorkflow("expert_response_ready", event)
		env.SignalWorkflow("expert_response_ready", event)
	}, time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{Summary: "Finished"}, caller())
	}, 5*time.Minute)
	env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem(), Experts: map[experts.Role]config.AgentRef{experts.Spec: {Namespace: "team", Name: "spec"}}})
	require.NoError(t, env.GetWorkflowError())
	require.NoError(t, sent.err)
	require.NoError(t, done.err)
	require.Len(t, notices, busyAttempts+1)
	for _, attempt := range notices[1:] {
		require.Equal(t, notices[0], attempt)
	}
	require.Equal(t, caller().SessionID, notices[0].SessionID)
	require.Equal(t, experts.MessageResponse{TaskID: "message-1"}, sent.value)
	require.Contains(t, notices[0].Message, `task_id "message-1"`)
	require.Contains(t, notices[0].Message, "br_get_expert_response")
	require.NotContains(t, notices[0].Message, "task-1")
}

func TestBusyDispatchRetriesUnderOriginalRequestIDAndReportsFailure(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	registerExpertCreation(env)
	var attempts []kagent.SendRequest
	env.RegisterActivityWithOptions(func(_ context.Context, r kagent.SendRequest) (kagent.TaskRef, error) {
		attempts = append(attempts, r)
		return kagent.TaskRef{}, temporal.NewNonRetryableApplicationError("busy", conversationNotAccepted, nil)
	}, activity.RegisterOptions{Name: "Send"})
	var notices []kagent.ConversationNotice
	env.RegisterActivityWithOptions(func(_ context.Context, r kagent.ConversationNotice) (kagent.TaskRef, error) {
		notices = append(notices, r)
		return kagent.TaskRef{TaskID: "notice-task", SessionID: r.SessionID}, nil
	}, activity.RegisterOptions{Name: "DeliverResponseNotice"})
	var sent, done updateResult
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("send_expert_message", "send", &sent, experts.MessageRequest{ExpertID: "spec", Message: "Question"}, caller(), "original-id")
	}, time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{Summary: "Finished"}, caller())
	}, 10*time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem(), Experts: map[experts.Role]config.AgentRef{experts.Spec: {Namespace: "team", Name: "spec"}}})
	require.NoError(t, env.GetWorkflowError())
	require.NoError(t, sent.err)
	require.NoError(t, done.err)
	require.Equal(t, experts.MessageResponse{TaskID: "original-id"}, sent.value)
	require.Len(t, attempts, 3)
	for _, attempt := range attempts {
		require.Equal(t, "original-id", attempt.MessageID)
	}
	require.Len(t, notices, 1)
	require.Contains(t, notices[0].Message, `task_id "original-id" could not be sent`)
	require.Contains(t, notices[0].Message, "The destination conversation is busy. This message was not accepted; try again when the conversation is available.")
	value, err := env.QueryWorkflow("expert_response", "original-id")
	require.NoError(t, err)
	var response expertResponse
	require.NoError(t, value.Get(&response))
	require.Equal(t, "failed", response.Status)
	require.Equal(t, "The destination conversation is busy. This message was not accepted; try again when the conversation is available.", response.Error)
}

func TestContinuationRetainsRequestAndDeliversSuccessiveNotices(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	registerExpertCreation(env)
	var sends []kagent.SendRequest
	var notices []kagent.ConversationNotice
	env.RegisterActivityWithOptions(func(_ context.Context, r kagent.SendRequest) (kagent.TaskRef, error) {
		sends = append(sends, r)
		return kagent.TaskRef{TaskID: "task-1", SessionID: "spec-session"}, nil
	}, activity.RegisterOptions{Name: "Send"})
	env.RegisterActivityWithOptions(func(_ context.Context, r kagent.ConversationNotice) (kagent.TaskRef, error) {
		notices = append(notices, r)
		return kagent.TaskRef{TaskID: "notice", SessionID: r.SessionID}, nil
	}, activity.RegisterOptions{Name: "DeliverResponseNotice"})
	var first, second, third, wrong, unknown, done updateResult
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("send_expert_message", "one", &first, experts.MessageRequest{ExpertID: "spec", Message: "Question"}, caller(), "request-1")
	}, time.Second)
	for i := 0; i < 3; i++ {
		env.RegisterDelayedCallback(func() {
			event := ResponseReady{TaskID: "request-1", ProviderTaskID: "task-1", SessionID: "spec-session", EventID: fmt.Sprintf("event-%d", i)}
			env.SignalWorkflow(responseReadySignal, event)
			env.SignalWorkflow(responseReadySignal, event)
		}, time.Duration(i*2+2)*time.Second)
	}
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow(messageExpertUpdate, "two", &second, experts.MessageRequest{ExpertID: "spec", Message: "First reply", TaskID: "request-1"}, caller(), "reply-1")
	}, 3*time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow(messageExpertUpdate, "three", &third, experts.MessageRequest{ExpertID: "spec", Message: "Second reply", TaskID: "request-1"}, caller(), "reply-2")
	}, 5*time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow(messageExpertUpdate, "wrong", &wrong, experts.MessageRequest{ExpertID: "review", Message: "reply", TaskID: "request-1"}, caller(), "wrong")
		env.UpdateWorkflow(messageExpertUpdate, "unknown", &unknown, experts.MessageRequest{ExpertID: "spec", Message: "reply", TaskID: "missing"}, caller(), "unknown")
	}, 7*time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow(completeWorkItemUpdate, "done", &done, workitems.CompleteRequest{Summary: "Finished"}, caller())
	}, 8*time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem(), Experts: map[experts.Role]config.AgentRef{experts.Spec: {Namespace: "team", Name: "spec"}, experts.Review: {Namespace: "team", Name: "review"}}})
	require.NoError(t, env.GetWorkflowError())
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	require.NoError(t, third.err)
	require.Error(t, wrong.err)
	require.Error(t, unknown.err)
	require.Equal(t, experts.MessageResponse{TaskID: "request-1"}, second.value)
	require.Equal(t, second.value, third.value)
	require.Len(t, sends, 3)
	require.Empty(t, sends[0].TaskID)
	for i, r := range sends[1:] {
		require.Equal(t, "task-1", r.TaskID)
		require.Equal(t, "spec-session", r.SessionID)
		require.Equal(t, "request-1", r.BriquettesTaskID)
		require.Equal(t, fmt.Sprintf("reply-%d", i+1), r.MessageID)
	}
	require.Len(t, notices, 3)
	require.NotEqual(t, notices[0].MessageID, notices[1].MessageID)
	require.NotEqual(t, notices[1].MessageID, notices[2].MessageID)
}

func TestFailedContinuationsHaveDistinctNotices(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	registerExpertCreation(env)
	var sends []kagent.SendRequest
	var notices []kagent.ConversationNotice
	env.RegisterActivityWithOptions(func(_ context.Context, r kagent.SendRequest) (kagent.TaskRef, error) {
		sends = append(sends, r)
		if r.TaskID != "" {
			return kagent.TaskRef{}, temporal.NewNonRetryableApplicationError("rejected", expertDispatchRejected, nil)
		}
		return kagent.TaskRef{TaskID: "task-1", SessionID: "spec-session"}, nil
	}, activity.RegisterOptions{Name: "Send"})
	env.RegisterActivityWithOptions(func(_ context.Context, r kagent.ConversationNotice) (kagent.TaskRef, error) {
		notices = append(notices, r)
		return kagent.TaskRef{TaskID: "notice", SessionID: r.SessionID}, nil
	}, activity.RegisterOptions{Name: "DeliverResponseNotice"})
	var first, second, third, wrong, unknown, done updateResult
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("send_expert_message", "one", &first, experts.MessageRequest{ExpertID: "spec", Message: "Question"}, caller(), "request-1")
	}, time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow(messageExpertUpdate, "two", &second, experts.MessageRequest{ExpertID: "spec", Message: "First reply", TaskID: "request-1"}, caller(), "reply-1")
	}, 3*time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow(messageExpertUpdate, "three", &third, experts.MessageRequest{ExpertID: "spec", Message: "Second reply", TaskID: "request-1"}, caller(), "reply-2")
	}, 5*time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow(messageExpertUpdate, "wrong", &wrong, experts.MessageRequest{ExpertID: "review", Message: "reply", TaskID: "request-1"}, caller(), "wrong")
		env.UpdateWorkflow(messageExpertUpdate, "unknown", &unknown, experts.MessageRequest{ExpertID: "spec", Message: "reply", TaskID: "missing"}, caller(), "unknown")
	}, 7*time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow(completeWorkItemUpdate, "done", &done, workitems.CompleteRequest{Summary: "Finished"}, caller())
	}, 8*time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem(), Experts: map[experts.Role]config.AgentRef{experts.Spec: {Namespace: "team", Name: "spec"}, experts.Review: {Namespace: "team", Name: "review"}}})
	require.NoError(t, env.GetWorkflowError())
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	require.NoError(t, third.err)
	require.Error(t, wrong.err)
	require.Error(t, unknown.err)
	require.Equal(t, experts.MessageResponse{TaskID: "request-1"}, second.value)
	require.Equal(t, second.value, third.value)
	require.Len(t, sends, 3)
	require.Empty(t, sends[0].TaskID)
	for i, r := range sends[1:] {
		require.Equal(t, "task-1", r.TaskID)
		require.Equal(t, "spec-session", r.SessionID)
		require.Equal(t, "request-1", r.BriquettesTaskID)
		require.Equal(t, fmt.Sprintf("reply-%d", i+1), r.MessageID)
	}
	require.Len(t, notices, 2)
	require.NotEqual(t, notices[0].MessageID, notices[1].MessageID)
}

func TestBusyThenUncertainDispatchDoesNotClaimNonacceptance(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	registerExpertCreation(env)
	var attempts []kagent.SendRequest
	env.RegisterActivityWithOptions(func(_ context.Context, r kagent.SendRequest) (kagent.TaskRef, error) {
		attempts = append(attempts, r)
		if len(attempts) == 1 {
			return kagent.TaskRef{}, temporal.NewNonRetryableApplicationError("busy", conversationNotAccepted, nil)
		}
		return kagent.TaskRef{}, fmt.Errorf("connection lost")
	}, activity.RegisterOptions{Name: "Send"})
	var notices []kagent.ConversationNotice
	env.RegisterActivityWithOptions(func(_ context.Context, r kagent.ConversationNotice) (kagent.TaskRef, error) {
		notices = append(notices, r)
		return kagent.TaskRef{TaskID: "notice-task", SessionID: r.SessionID}, nil
	}, activity.RegisterOptions{Name: "DeliverResponseNotice"})
	var sent, done updateResult
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("send_expert_message", "send", &sent, experts.MessageRequest{ExpertID: "spec", Message: "Question"}, caller(), "original-id")
	}, time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{Summary: "Finished"}, caller())
	}, 10*time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem(), Experts: map[experts.Role]config.AgentRef{experts.Spec: {Namespace: "team", Name: "spec"}}})
	require.NoError(t, env.GetWorkflowError())
	require.NoError(t, sent.err)
	require.NoError(t, done.err)
	require.Equal(t, experts.MessageResponse{TaskID: "original-id"}, sent.value)
	require.Len(t, attempts, 2)
	for _, attempt := range attempts {
		require.Equal(t, "original-id", attempt.MessageID)
	}
	require.Len(t, notices, 1)
	require.Contains(t, notices[0].Message, "could not be confirmed")
	require.NotContains(t, notices[0].Message, "was not accepted")
	value, err := env.QueryWorkflow("expert_response", "original-id")
	require.NoError(t, err)
	var response expertResponse
	require.NoError(t, value.Get(&response))
	require.Equal(t, "dispatch_unconfirmed", response.Status)
	require.Empty(t, response.Error)
}
