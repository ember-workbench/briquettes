package coordination

import (
	"bytes"
	"context"

	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"

	"github.com/ember-workbench/briquettes/internal/sandboxes"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

// RequestSandbox accepts one preparation on the caller's open work item.
// It returns recorded status without waiting for creation, clone, or notification.
func (s *Service) RequestSandbox(ctx context.Context, caller workitems.Attribution) (sandboxes.RequestResponse, error) {
	item, err := s.GetConversationWorkItem(ctx, caller)
	if err != nil {
		return sandboxes.RequestResponse{}, err
	}
	h, err := s.Client.UpdateWorkflow(ctx, client.UpdateWorkflowOptions{WorkflowID: workflowID(item.ID), UpdateName: requestSandboxUpdate, Args: []any{caller}, WaitForStage: client.WorkflowUpdateStageCompleted})
	if err != nil {
		return sandboxes.RequestResponse{}, classifyError(err)
	}
	var result sandboxes.RequestResponse
	if err = h.Get(ctx, &result); err != nil {
		return result, classifyError(err)
	}
	return result, nil
}

// ResolveSandbox finds the unique open item associated with the caller's conversation.
// Owning foremen must also match their recorded actor identity.
// Discovery is eventually consistent; missing visibility fails without any global sandbox fallback.
// Only histories whose visibility metadata records this conversation are queried.
// The retained reference is an association check, not verification of caller credentials.
func (s *Service) ResolveSandbox(ctx context.Context, caller workitems.Attribution) (sandboxes.Binding, error) {
	if err := workitems.ValidateSession(caller); err != nil {
		return sandboxes.Binding{}, err
	}
	var found *workitems.WorkItem
	request := &workflowservice.ListWorkflowExecutionsRequest{Query: workItemVisibilityQuery, PageSize: conversationVisibilityPageSize}
	for {
		page, err := s.Client.ListWorkflow(ctx, request)
		if err != nil {
			return sandboxes.Binding{}, classifyError(err)
		}
		for _, execution := range page.Executions {
			item, err := s.conversationCandidate(ctx, execution, caller.SessionID)
			if err != nil {
				return sandboxes.Binding{}, err
			}
			if item == nil {
				continue
			}
			if item.Foreman.SessionID == caller.SessionID {
				if err := workitems.ValidateOwner(item.Foreman, caller); err != nil {
					return sandboxes.Binding{}, err
				}
			}
			if found != nil {
				return sandboxes.Binding{}, workitems.ErrInvalid
			}
			found = item
		}
		if len(page.NextPageToken) == 0 {
			break
		}
		if bytes.Equal(page.NextPageToken, request.NextPageToken) {
			return sandboxes.Binding{}, workitems.ErrUnavailable
		}
		request.NextPageToken = page.NextPageToken
	}
	if found == nil {
		return sandboxes.Binding{}, workitems.ErrUnavailable
	}
	if found.Status != workitems.StatusOpen || found.Sandbox == nil {
		return sandboxes.Binding{}, workitems.ErrInvalid
	}
	value, err := s.Client.QueryWorkflow(ctx, workflowID(found.ID), "", sandboxBindingQuery, caller.SessionID)
	if err != nil {
		return sandboxes.Binding{}, classifyError(err)
	}
	var binding sandboxes.Binding
	if err = value.Get(&binding); err != nil {
		return binding, classifyError(err)
	}
	return binding, nil
}

// sandboxConversation checks the recorded owner and expert associations once per item.
func sandboxConversation(item workitems.WorkItem, sessionID string) bool {
	if sessionID == "" {
		return false
	}
	if item.Foreman.SessionID == sessionID {
		return true
	}
	for _, expert := range item.Experts {
		if expert.SessionID == sessionID {
			return true
		}
	}
	return false
}
