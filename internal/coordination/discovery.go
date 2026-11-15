package coordination

import (
	"context"
	"fmt"

	"go.temporal.io/api/workflowservice/v1"

	"github.com/ember-workbench/briquettes/internal/workitems"
)

const workItemVisibilityQuery = "WorkflowType = '" + workflowName + "'"

// FindWorkItems returns all retained items, consuming only backend paging.
func (s *Service) FindWorkItems(ctx context.Context) ([]workitems.WorkItem, error) {
	items := []workitems.WorkItem{}
	request := &workflowservice.ListWorkflowExecutionsRequest{Query: workItemVisibilityQuery}
	for {
		page, err := s.Client.ListWorkflow(ctx, request)
		if err != nil {
			return nil, publicError(ctx, err)
		}
		for _, execution := range page.Executions {
			if execution.Execution == nil {
				return nil, fmt.Errorf("missing visibility identity: %w", workitems.ErrUnavailable)
			}
			value, err := s.Client.QueryWorkflow(ctx, execution.Execution.WorkflowId, "", stateQuery)
			if err != nil {
				return nil, publicError(ctx, err)
			}
			var item workitems.WorkItem
			if err := value.Get(&item); err != nil {
				return nil, publicError(ctx, err)
			}
			items = append(items, item)
		}
		if len(page.NextPageToken) == 0 {
			return items, nil
		}
		request.NextPageToken = page.NextPageToken
	}
}
