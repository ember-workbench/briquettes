package coordination

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	commonpb "go.temporal.io/api/common/v1"
	workflowpb "go.temporal.io/api/workflow/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/mocks"

	"github.com/ember-workbench/briquettes/internal/workitems"
)

type encoded struct{ value any }

func (e encoded) HasValue() bool { return e.value != nil }
func (e encoded) Get(target any) error {
	b, err := json.Marshal(e.value)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, target)
}

func TestFindWorkItemsAcrossVisibilityPages(t *testing.T) {
	tc := &mocks.Client{}
	s := &Service{Client: tc}
	tc.On("ListWorkflow", mock.Anything, mock.MatchedBy(func(r *workflowservice.ListWorkflowExecutionsRequest) bool {
		return r.Query == "WorkflowType = 'BriquettesWorkItem'" && len(r.NextPageToken) == 0
	})).Return(&workflowservice.ListWorkflowExecutionsResponse{Executions: []*workflowpb.WorkflowExecutionInfo{{Execution: &commonpb.WorkflowExecution{WorkflowId: "briquettes-work-item-first"}}}, NextPageToken: []byte("page2")}, nil).Once()
	tc.On("ListWorkflow", mock.Anything, mock.MatchedBy(func(r *workflowservice.ListWorkflowExecutionsRequest) bool { return string(r.NextPageToken) == "page2" })).Return(&workflowservice.ListWorkflowExecutionsResponse{Executions: []*workflowpb.WorkflowExecutionInfo{{Execution: &commonpb.WorkflowExecution{WorkflowId: "briquettes-work-item-second"}}}}, nil).Once()
	for _, id := range []string{"first", "second"} {
		tc.On("QueryWorkflow", mock.Anything, "briquettes-work-item-"+id, "", "work_item").Return(encoded{workitems.WorkItem{ID: id}}, nil).Once()
	}
	items, err := s.FindWorkItems(context.Background())
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.Equal(t, "first", items[0].ID)
	require.Equal(t, "second", items[1].ID)
	tc.AssertExpectations(t)
}

func TestFindWorkItemsEmptyAndCancelled(t *testing.T) {
	tc := &mocks.Client{}
	s := &Service{Client: tc}
	tc.On("ListWorkflow", mock.Anything, mock.Anything).Return(&workflowservice.ListWorkflowExecutionsResponse{}, nil).Once()
	items, err := s.FindWorkItems(context.Background())
	require.NoError(t, err)
	require.NotNil(t, items)
	require.Empty(t, items)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	tc.On("ListWorkflow", ctx, mock.Anything).Return((*workflowservice.ListWorkflowExecutionsResponse)(nil), context.Canceled).Once()
	_, err = s.FindWorkItems(ctx)
	require.ErrorIs(t, err, context.Canceled)
}

func TestFindWorkItemsRejectsNonadvancingPagination(t *testing.T) {
	tc := &mocks.Client{}
	s := &Service{Client: tc}
	tc.On("ListWorkflow", mock.Anything, mock.Anything).Return(&workflowservice.ListWorkflowExecutionsResponse{NextPageToken: []byte("same")}, nil).Twice()
	_, err := s.FindWorkItems(t.Context())
	require.ErrorIs(t, err, workitems.ErrUnavailable)
	tc.AssertExpectations(t)
}
