package coordination

import (
	"context"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/mocks"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/experts"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

func TestCreateWorkItemBindsForemanWithoutIntake(t *testing.T) {
	tc := &mocks.Client{}
	s := &Service{Client: tc, Config: &config.Config{Repositories: map[string]config.RepositoryConfig{"demo": {URL: "https://github.com/example/demo.git", Sandbox: &config.SandboxTemplateRef{Namespace: "briquettes", Template: "markdown"}}}}}
	r := workitems.CreateRequest{Title: "Task", Description: "Details", Repository: "demo"}
	var saved WorkItemInput
	tc.On("ExecuteWorkflow", mock.Anything, mock.MatchedBy(func(o client.StartWorkflowOptions) bool {
		return o.ID == "briquettes-work-item-"+creationID(caller().SessionID)
	}), "BriquettesWorkItem", mock.Anything).Run(func(args mock.Arguments) { saved = args.Get(3).(WorkItemInput) }).Return((*mocks.WorkflowRun)(nil), nil).Once()
	id, err := s.CreateWorkItem(context.Background(), r, caller())
	require.NoError(t, err)
	require.Equal(t, creationID(caller().SessionID), id)
	s.Config.Repositories["demo"].Sandbox.Template = "changed"
	require.Equal(t, "markdown", saved.SandboxTemplate.Template)
	require.Equal(t, "briquettes", saved.SandboxTemplate.Namespace)
	require.Nil(t, saved.Item.Sandbox)
	require.Equal(t, caller().SessionID, saved.Item.Foreman.SessionID)
	require.Equal(t, caller().ActorID, saved.Item.Foreman.ActorID)
	tc.AssertNotCalled(t, "QueryWorkflow", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
	tc.On("ExecuteWorkflow", mock.Anything, mock.Anything, "BriquettesWorkItem", mock.Anything).Return((*mocks.WorkflowRun)(nil), serviceerror.NewWorkflowExecutionAlreadyStarted("exists", "", "")).Twice()
	tc.On("QueryWorkflow", mock.Anything, "briquettes-work-item-"+id, "", "work_item").Return(encoded{saved.Item}, nil)
	same, err := s.CreateWorkItem(context.Background(), r, caller())
	require.NoError(t, err)
	require.Equal(t, id, same)
	r.Title = "Different"
	_, err = s.CreateWorkItem(context.Background(), r, caller())
	require.ErrorIs(t, err, workitems.ErrInvalid)
	tc.AssertExpectations(t)
}

func TestMessageWithoutWorkItemFailsBeforeDispatch(t *testing.T) {
	tc := &mocks.Client{}
	s := &Service{Client: tc}
	tc.On("QueryWorkflow", mock.Anything, "briquettes-work-item-"+creationID(caller().SessionID), "", "work_item").Return(nil, serviceerror.NewNotFound("missing"))
	_, err := s.SendExpertMessage(context.Background(), experts.Triage, experts.MessageRequest{Message: "Hello"}, caller())
	require.ErrorIs(t, err, workitems.ErrInvalid)
	tc.AssertNotCalled(t, "UpdateWorkflow", mock.Anything, mock.Anything)
}

func TestWorkItemCompletedRetryAfterClosure(t *testing.T) {
	tc := &mocks.Client{}
	s := &Service{Client: tc}
	item := openItem()
	item.ID = creationID(caller().SessionID)
	item.Status = "completed"
	item.Completion = &workitems.Completion{Summary: "Done", Caller: caller()}
	tc.On("QueryWorkflow", mock.Anything, workflowID(creationID(caller().SessionID)), "", "work_item").Return(encoded{item}, nil)
	got, err := s.CompleteWorkItem(context.Background(), workitems.CompleteRequest{Summary: "Done"}, caller())
	require.NoError(t, err)
	require.Equal(t, item, got)
	_, err = s.CompleteWorkItem(context.Background(), workitems.CompleteRequest{Summary: "Different"}, caller())
	require.ErrorIs(t, err, workitems.ErrInvalid)
	tc.AssertNotCalled(t, "UpdateWorkflow", mock.Anything, mock.Anything)
}

func TestWorkItemCompletionClosesDuringUpdate(t *testing.T) {
	for _, summary := range []string{"Done", "Different"} {
		t.Run(summary, func(t *testing.T) {
			tc := &mocks.Client{}
			s := &Service{Client: tc}
			open := openItem()
			open.ID = creationID(caller().SessionID)
			closed := open
			closed.Status = "completed"
			closed.Completion = &workitems.Completion{Summary: "Done", Caller: caller()}
			tc.On("QueryWorkflow", mock.Anything, workflowID(creationID(caller().SessionID)), "", "work_item").Return(encoded{open}, nil).Once()
			tc.On("UpdateWorkflow", mock.Anything, mock.Anything).Return((*mocks.WorkflowUpdateHandle)(nil), serviceerror.NewNotFound("closed")).Once()
			tc.On("QueryWorkflow", mock.Anything, workflowID(creationID(caller().SessionID)), "", "work_item").Return(encoded{closed}, nil).Once()
			item, err := s.CompleteWorkItem(context.Background(), workitems.CompleteRequest{Summary: summary}, caller())
			if summary == "Done" {
				require.NoError(t, err)
				require.Equal(t, closed, item)
			} else {
				require.ErrorIs(t, err, workitems.ErrInvalid)
			}
		})
	}
}

func TestCompletionRejectsMismatchedOwner(t *testing.T) {
	for _, field := range []string{"actor", "session"} {
		t.Run(field, func(t *testing.T) {
			tc := &mocks.Client{}
			item := openItem()
			item.ID = creationID(caller().SessionID)
			item.Status = "completed"
			item.Completion = &workitems.Completion{Summary: "Done", Caller: caller()}
			if field == "actor" {
				item.Foreman.ActorID = "other-actor"
			} else {
				item.Foreman.SessionID = "other-session"
			}
			tc.On("QueryWorkflow", mock.Anything, workflowID(item.ID), "", "work_item").Return(encoded{item}, nil).Once()
			s := &Service{Client: tc}
			_, err := s.CompleteWorkItem(context.Background(), workitems.CompleteRequest{Summary: "Done"}, caller())
			require.ErrorIs(t, err, workitems.ErrInvalid)
			tc.AssertNotCalled(t, "UpdateWorkflow", mock.Anything, mock.Anything)
		})
	}
}

func TestFailedExpertResponseIncludesBusyError(t *testing.T) {
	tc := &mocks.Client{}
	s := &Service{Client: tc}
	item := openItem()
	item.ID = creationID(caller().SessionID)
	tc.On("QueryWorkflow", mock.Anything, workflowID(item.ID), "", stateQuery).Return(encoded{item}, nil)
	tc.On("QueryWorkflow", mock.Anything, workflowID(item.ID), "", expertResponseQuery, experts.Triage, "request-1").Return(encoded{expertResponse{Status: "failed", Error: "The destination conversation is busy. This message was not accepted; try again when the conversation is available."}}, nil)
	got, err := s.GetExpertResponse(t.Context(), experts.Triage, experts.ResponseRequest{RequestID: "request-1"}, caller())
	require.NoError(t, err)
	require.Equal(t, "failed", got.Status)
	require.Equal(t, "The destination conversation is busy. This message was not accepted; try again when the conversation is available.", got.Error)
	require.Empty(t, got.Response)
}
