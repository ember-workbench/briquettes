package coordination

import (
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	commonpb "go.temporal.io/api/common/v1"
	"go.temporal.io/api/serviceerror"
	workflowpb "go.temporal.io/api/workflow/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/mocks"

	"github.com/ember-workbench/briquettes/internal/workitems"
)

func conversationExecution(t *testing.T, id string, sessions ...string) *workflowpb.WorkflowExecutionInfo {
	t.Helper()
	roles := make(map[string]string, len(sessions))
	for _, session := range sessions {
		roles[session] = "spec"
	}
	payload, err := converter.GetDefaultDataConverter().ToPayload(roles)
	require.NoError(t, err)
	return &workflowpb.WorkflowExecutionInfo{
		Execution: &commonpb.WorkflowExecution{WorkflowId: "briquettes-work-item-" + id},
		Memo:      &commonpb.Memo{Fields: map[string]*commonpb.Payload{"briquettes_conversations": payload}},
	}
}

func TestConversationLookupDoesNotQueryUnrelatedWorkflowHistories(t *testing.T) {
	tc := &mocks.Client{}
	s := Service{Client: tc}
	tc.On("QueryWorkflow", mock.Anything, workflowID(creationID("expert-1")), "", stateQuery).Return(nil, serviceerror.NewNotFound("no owner item")).Once()
	payload, err := converter.GetDefaultDataConverter().ToPayload(map[string]string{"expert-1": "spec"})
	require.NoError(t, err)
	tc.On("ListWorkflow", mock.Anything, mock.Anything).Return(&workflowservice.ListWorkflowExecutionsResponse{Executions: []*workflowpb.WorkflowExecutionInfo{{Execution: &commonpb.WorkflowExecution{WorkflowId: "briquettes-work-item-unrelated"}}, {Execution: &commonpb.WorkflowExecution{WorkflowId: "briquettes-work-item-item-1"}, Memo: &commonpb.Memo{Fields: map[string]*commonpb.Payload{"briquettes_conversations": payload}}}}}, nil).Once()
	tc.On("QueryWorkflow", mock.Anything, "briquettes-work-item-item-1", "", stateQuery).Return(encoded{workitems.WorkItem{ID: "item-1", Experts: map[string]workitems.ExpertSession{"spec": {SessionID: "expert-1"}}}}, nil).Once()
	item, err := s.FindConversationWorkItem(t.Context(), "expert-1")
	require.NoError(t, err)
	require.Equal(t, "item-1", item.ID)
	tc.AssertExpectations(t)
}
