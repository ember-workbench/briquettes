package coordination

import (
	"context"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/mocks"

	"github.com/ember-workbench/briquettes/internal/workitems"
)

func TestCancelWorkItemUsesGracefulCancellation(t *testing.T) {
	for _, state := range []string{"open", "completed", "canceled"} {
		t.Run(state, func(t *testing.T) {
			tc := &mocks.Client{}
			s := Service{Client: tc}
			tc.On("QueryWorkflow", mock.Anything, "briquettes-work-item-item-1", "", "work_item").Return(encoded{workitems.WorkItem{ID: "item-1", Status: state}}, nil).Once()
			if state == "open" {
				handle := &mocks.WorkflowUpdateHandle{}
				handle.On("Get", mock.Anything, mock.Anything).Return(func(_ context.Context, value any) error {
					value.(*workitems.WorkItem).CancellationRequested = true
					return nil
				}).Once()
				tc.On("UpdateWorkflow", mock.Anything, mock.MatchedBy(func(options client.UpdateWorkflowOptions) bool {
					return options.WorkflowID == "briquettes-work-item-item-1" && options.UpdateName == "request_cancellation"
				})).Return(handle, nil).Once()
			}
			err := s.CancelWorkItem(context.Background(), "item-1")
			if state == "completed" {
				require.ErrorIs(t, err, workitems.ErrInvalid)
			} else {
				require.NoError(t, err)
			}
			tc.AssertExpectations(t)
		})
	}
}
