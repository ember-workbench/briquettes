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
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/triage"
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
	var requests []kagent.SendRequest
	env.RegisterActivityWithOptions(func(_ context.Context, r kagent.SendRequest) (kagent.TaskRef, error) {
		requests = append(requests, r)
		id := "task-1"
		if len(requests) == 2 {
			id = "task-2"
		}
		return kagent.TaskRef{TaskID: id, SessionID: "expert-session"}, nil
	}, activity.RegisterOptions{Name: "Send"})
	var first, second, done updateResult
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("send_triage_message", "one", &first, triage.MessageRequest{Message: "First question"}, caller(), "message-1")
	}, time.Second)
	env.RegisterDelayedCallback(func() {
		require.NoError(t, first.err)
		require.Equal(t, triage.MessageResponse{ResponseID: "task-1"}, first.value)
		v, err := env.QueryWorkflow("work_item")
		require.NoError(t, err)
		var item workitems.WorkItem
		require.NoError(t, v.Get(&item))
		require.Equal(t, "expert-session", item.Experts["triage"].SessionID)
		require.Equal(t, "task-1", item.Experts["triage"].Tasks[0].TaskID)
		env.UpdateWorkflow("send_triage_message", "two", &second, triage.MessageRequest{Message: "Follow up"}, caller(), "message-2")
	}, 2*time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{WorkItemID: "item-1", Summary: "Finished"}, caller())
	}, 3*time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem(), Triage: config.AgentRef{Namespace: "briquettes", Name: "triage"}})
	require.NoError(t, env.GetWorkflowError())
	require.NoError(t, second.err)
	require.NoError(t, done.err)
	require.Len(t, requests, 2)
	require.Empty(t, requests[0].SessionID)
	require.Equal(t, "expert-session", requests[1].SessionID)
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
	var bad, done updateResult
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("complete_work_item", "bad", &bad, workitems.CompleteRequest{WorkItemID: "item-1", Summary: " "}, caller())
	}, time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{WorkItemID: "item-1", Summary: "Done"}, caller())
	}, 2*time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem()})
	require.NoError(t, env.GetWorkflowError())
	require.Error(t, bad.err)
}

func TestOverlappingSendsReuseFirstAcceptedSession(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.RegisterActivityWithOptions(func(context.Context, kagent.SendRequest) (kagent.TaskRef, error) { return kagent.TaskRef{}, nil }, activity.RegisterOptions{Name: "Send"})
	env.OnActivity("Send", mock.Anything, mock.MatchedBy(func(r kagent.SendRequest) bool { return r.SessionID == "" && r.Message == "First" })).After(2*time.Second).Return(kagent.TaskRef{TaskID: "task-1", SessionID: "expert-session"}, nil).Once()
	env.OnActivity("Send", mock.Anything, mock.MatchedBy(func(r kagent.SendRequest) bool { return r.SessionID == "expert-session" && r.Message == "Second" })).Return(kagent.TaskRef{}, fmt.Errorf("session busy")).Once()
	var first, second, done updateResult
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("send_triage_message", "first", &first, triage.MessageRequest{Message: "First"}, caller(), "one")
	}, time.Second)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("send_triage_message", "second", &second, triage.MessageRequest{Message: "Second"}, caller(), "two")
	}, 1500*time.Millisecond)
	env.RegisterDelayedCallback(func() {
		env.UpdateWorkflow("complete_work_item", "done", &done, workitems.CompleteRequest{WorkItemID: "item-1", Summary: "Done"}, caller())
	}, 5*time.Second)
	env.ExecuteWorkflow(WorkItemWorkflow, WorkItemInput{Item: openItem()})
	require.NoError(t, env.GetWorkflowError())
	require.NoError(t, first.err)
	require.Error(t, second.err)
	var item workitems.WorkItem
	require.NoError(t, env.GetWorkflowResult(&item))
	require.Len(t, item.Experts["triage"].Tasks, 1)
	env.AssertExpectations(t)
}
