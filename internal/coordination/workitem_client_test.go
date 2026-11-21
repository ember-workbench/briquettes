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
	s := &Service{Client: tc, Config: &config.Config{Repositories: map[string]config.RepositoryConfig{"demo": {URL: "https://github.com/example/demo.git"}}}}
	r := workitems.CreateRequest{Title: "Task", Description: "Details", Repository: "demo"}
	var saved WorkItemInput
	tc.On("ExecuteWorkflow", mock.Anything, mock.MatchedBy(func(o client.StartWorkflowOptions) bool {
		return o.ID == "briquettes-work-item-"+creationID(caller().SessionID)
	}), "BriquettesWorkItem", mock.Anything).Run(func(args mock.Arguments) { saved = args.Get(3).(WorkItemInput) }).Return((*mocks.WorkflowRun)(nil), nil).Once()
	id, err := s.CreateWorkItem(context.Background(), r, caller())
	require.NoError(t, err)
	require.Equal(t, creationID(caller().SessionID), id)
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
	item.Status = "completed"
	item.Completion = &workitems.Completion{Summary: "Done", Caller: caller()}
	tc.On("QueryWorkflow", mock.Anything, "briquettes-work-item-item-1", "", "work_item").Return(encoded{item}, nil)
	got, err := s.CompleteWorkItem(context.Background(), workitems.CompleteRequest{WorkItemID: "item-1", Summary: "Done"}, caller())
	require.NoError(t, err)
	require.Equal(t, item, got)
	_, err = s.CompleteWorkItem(context.Background(), workitems.CompleteRequest{WorkItemID: "item-1", Summary: "Different"}, caller())
	require.ErrorIs(t, err, workitems.ErrInvalid)
	tc.AssertNotCalled(t, "UpdateWorkflow", mock.Anything, mock.Anything)
}

func TestWorkItemCompletionClosesDuringUpdate(t *testing.T) {
	for _, summary := range []string{"Done", "Different"} {
		t.Run(summary, func(t *testing.T) {
			tc := &mocks.Client{}
			s := &Service{Client: tc}
			open := openItem()
			closed := open
			closed.Status = "completed"
			closed.Completion = &workitems.Completion{Summary: "Done", Caller: caller()}
			tc.On("QueryWorkflow", mock.Anything, "briquettes-work-item-item-1", "", "work_item").Return(encoded{open}, nil).Once()
			tc.On("UpdateWorkflow", mock.Anything, mock.Anything).Return((*mocks.WorkflowUpdateHandle)(nil), serviceerror.NewNotFound("closed")).Once()
			tc.On("QueryWorkflow", mock.Anything, "briquettes-work-item-item-1", "", "work_item").Return(encoded{closed}, nil).Once()
			item, err := s.CompleteWorkItem(context.Background(), workitems.CompleteRequest{WorkItemID: "item-1", Summary: summary}, caller())
			if summary == "Done" {
				require.NoError(t, err)
				require.Equal(t, closed, item)
			} else {
				require.ErrorIs(t, err, workitems.ErrInvalid)
			}
		})
	}
}
