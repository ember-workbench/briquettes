package coordination

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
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
		return kagent.TaskRef{TaskID: id, SessionID: "triage-session"}, nil
	}, activity.RegisterOptions{Name: "Send"})
	var first, second, done updateResult
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("send_expert_message", "one", &first, experts.Triage, experts.MessageRequest{Message: "First question"}, caller(), "message-1")
	}, time.Second)
	env.RegisterDelayedCallback(func() {
		require.NoError(t, first.err)
		require.Equal(t, experts.MessageResponse{ResponseID: "task-1"}, first.value)
		v, err := env.QueryWorkflow("work_item")
		require.NoError(t, err)
		var item workitems.WorkItem
		require.NoError(t, v.Get(&item))
		require.Equal(t, "triage-session", item.Experts["triage"].SessionID)
		require.Equal(t, "task-1", item.Experts["triage"].Tasks[0].TaskID)
		env.UpdateWorkflow("send_expert_message", "two", &second, experts.Triage, experts.MessageRequest{Message: "Follow up"}, caller(), "message-2")
	}, 2*time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{Summary: "Finished"}, caller())
	}, 3*time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem(), Experts: map[experts.Role]config.AgentRef{experts.Triage: {Namespace: "briquettes", Name: "triage"}}})
	require.NoError(t, env.GetWorkflowError())
	require.NoError(t, second.err)
	require.NoError(t, done.err)
	require.Len(t, requests, 2)
	require.Equal(t, "triage-session", requests[0].SessionID)
	require.Equal(t, "triage-session", requests[1].SessionID)
	require.Equal(t, "First question", requests[0].Message)
	require.Equal(t, "Follow up", requests[1].Message)
	var item workitems.WorkItem
	require.NoError(t, env.GetWorkflowResult(&item))
	require.Len(t, item.Experts["triage"].Tasks, 2)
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
	env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem(), Experts: map[experts.Role]config.AgentRef{experts.Triage: {Namespace: "briquettes", Name: "triage"}}})
	require.NoError(t, env.GetWorkflowError())
	require.Error(t, bad.err)
}

func TestOverlappingSendsReuseFirstAcceptedSession(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	registerExpertCreation(env)
	env.RegisterActivityWithOptions(func(context.Context, kagent.SendRequest) (kagent.TaskRef, error) { return kagent.TaskRef{}, nil }, activity.RegisterOptions{Name: "Send"})
	env.OnActivity("Send", mock.Anything, mock.MatchedBy(func(r kagent.SendRequest) bool { return r.SessionID == "triage-session" && r.Message == "First" })).After(2*time.Second).Return(kagent.TaskRef{TaskID: "task-1", SessionID: "triage-session"}, nil).Once()
	env.OnActivity("Send", mock.Anything, mock.MatchedBy(func(r kagent.SendRequest) bool { return r.SessionID == "triage-session" && r.Message == "Second" })).Return(kagent.TaskRef{}, fmt.Errorf("session busy")).Once()
	var first, second, done updateResult
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("send_expert_message", "first", &first, experts.Triage, experts.MessageRequest{Message: "First"}, caller(), "one")
	}, time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("send_expert_message", "second", &second, experts.Triage, experts.MessageRequest{Message: "Second"}, caller(), "two")
	}, 1500*time.Millisecond)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{Summary: "Done"}, caller())
	}, 5*time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem(), Experts: map[experts.Role]config.AgentRef{experts.Triage: {Namespace: "briquettes", Name: "triage"}}})
	require.NoError(t, env.GetWorkflowError())
	require.NoError(t, first.err)
	require.Error(t, second.err)
	var item workitems.WorkItem
	require.NoError(t, env.GetWorkflowResult(&item))
	require.Len(t, item.Experts["triage"].Tasks, 1)
	env.AssertExpectations(t)
}

func TestAllExpertsKeepSeparateContinuingSessions(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	registerExpertCreation(env)
	bindings := map[experts.Role]config.AgentRef{}
	for _, role := range []experts.Role{"triage", "researcher", "spec", "implement", "review"} {
		bindings[role] = config.AgentRef{Namespace: "briquettes", Name: string(role)}
	}
	requests := map[string][]kagent.SendRequest{}
	env.RegisterActivityWithOptions(func(_ context.Context, r kagent.SendRequest) (kagent.TaskRef, error) {
		requests[r.Target.Name] = append(requests[r.Target.Name], r)
		return kagent.TaskRef{TaskID: fmt.Sprintf("%s-task-%d", r.Target.Name, len(requests[r.Target.Name])), SessionID: r.Target.Name + "-session"}, nil
	}, activity.RegisterOptions{Name: "Send"})
	results := make([]updateResult, 10)
	roles := []experts.Role{"triage", "researcher", "spec", "implement", "review"}
	var unknown, done updateResult
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("send_expert_message", "unknown", &unknown, experts.Role("unknown"), experts.MessageRequest{Message: "Hello"}, caller(), "unknown")
	}, time.Millisecond)
	for i := range results {
		env.RegisterDelayedCallback(func() {
			if i > 0 {
				require.NoError(t, results[i-1].err)
				require.NoError(t, results[i-1].rejected)
			}
			role := roles[i%len(roles)]
			env.UpdateWorkflow("send_expert_message", fmt.Sprint(i), &results[i], role, experts.MessageRequest{Message: fmt.Sprintf("Question %d", i)}, caller(), fmt.Sprint(i))
		}, time.Duration(i+1)*time.Second)
	}
	env.RegisterDelayedCallback(func() {
		require.Error(t, unknown.err)
		v, err := env.QueryWorkflow("work_item")
		require.NoError(t, err)
		var item workitems.WorkItem
		require.NoError(t, v.Get(&item))
		for _, role := range roles {
			session := item.Experts[string(role)]
			require.Equal(t, string(role)+"-session", session.SessionID)
			require.Len(t, session.Tasks, 2)
			require.Equal(t, string(role)+"-task-1", session.Tasks[0].TaskID)
			require.Equal(t, string(role)+"-task-2", session.Tasks[1].TaskID)
			v, err := env.QueryWorkflow("expert_binding", role)
			require.NoError(t, err)
			var target config.AgentRef
			require.NoError(t, v.Get(&target))
			require.Equal(t, string(role), target.Name)
		}
		env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{Summary: "Done"}, caller())
	}, 11*time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem(), Experts: bindings})
	require.NoError(t, env.GetWorkflowError())
	for i, result := range results {
		require.NoError(t, result.err)
		require.NoError(t, result.rejected)
		require.Equal(t, experts.MessageResponse{ResponseID: fmt.Sprintf("%s-task-%d", roles[i%5], i/5+1)}, result.value)
	}
	require.Len(t, requests, 5)
	for i, role := range roles {
		r := requests[string(role)]
		require.Len(t, r, 2)
		require.Equal(t, string(role)+"-session", r[0].SessionID)
		require.Equal(t, string(role)+"-session", r[1].SessionID)
		require.Equal(t, fmt.Sprintf("Question %d", i), r[0].Message)
		require.Equal(t, fmt.Sprintf("Question %d", i+5), r[1].Message)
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
		env.UpdateWorkflow("send_expert_message", "one", &sent, experts.Triage, experts.MessageRequest{Message: "Go"}, caller(), "message")
	}, time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{Summary: "Done"}, caller())
	}, 2*time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem(), Experts: map[experts.Role]config.AgentRef{experts.Triage: {Namespace: "team", Name: "triage"}}})
	require.NoError(t, env.GetWorkflowError())
	require.NoError(t, sent.err)
}

func registerExpertCreation(env *testsuite.TestWorkflowEnvironment) {
	env.RegisterActivityWithOptions(func(_ context.Context, target config.AgentRef, _ string) (string, error) {
		return target.Name + "-session", nil
	}, activity.RegisterOptions{Name: "CreateExpertSession"})
}
