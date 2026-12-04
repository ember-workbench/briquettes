package coordination

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/experts"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const workflowIDPrefix = "briquettes-work-item-"

// Service coordinates work-item commands and reads expert responses. Its caller
// owns Client and Remote; configuration is immutable while the service is used.
type Service struct {
	Client client.Client
	Config *config.Config
	Remote Remote
}

func workflowID(id string) string { return workflowIDPrefix + id }

// GetWorkItem queries current or retained closed ticket state.
func (s *Service) GetWorkItem(ctx context.Context, id string) (workitems.WorkItem, error) {
	if !workitems.ValidID(id) {
		return workitems.WorkItem{}, workitems.ErrInvalid
	}
	value, err := s.Client.QueryWorkflow(ctx, workflowID(id), "", stateQuery)
	if err != nil {
		return workitems.WorkItem{}, classifyError(err)
	}
	var item workitems.WorkItem
	if err := value.Get(&item); err != nil {
		return item, classifyError(err)
	}
	return item, nil
}

// GetConversationWorkItem reads the current caller's retained work item without
// accepting an item ID. It verifies the recorded owner and returns ErrNotFound
// when the conversation has not created an item or retention has expired.
func (s *Service) GetConversationWorkItem(ctx context.Context, caller workitems.Attribution) (workitems.WorkItem, error) {
	if err := workitems.ValidateSession(caller); err != nil {
		return workitems.WorkItem{}, err
	}
	id := creationID(caller.SessionID)
	item, err := s.GetWorkItem(ctx, id)
	if err != nil {
		return workitems.WorkItem{}, err
	}
	if item.ID != id {
		return workitems.WorkItem{}, workitems.ErrInvalid
	}
	if err := workitems.ValidateOwner(item.Foreman, caller); err != nil {
		return workitems.WorkItem{}, err
	}
	return item, nil
}

func (s *Service) callerItem(ctx context.Context, caller workitems.Attribution) (workitems.WorkItem, error) {
	item, err := s.GetConversationWorkItem(ctx, caller)
	if errors.Is(err, workitems.ErrNotFound) {
		return item, fmt.Errorf("create a work item before messaging experts: %w", workitems.ErrInvalid)
	}
	return item, err
}

// SendExpertMessage durably queues a request for the owning item's expert.
// Cancellation stops waiting for the update. An already recorded request can
// continue in the background.
func (s *Service) SendExpertMessage(ctx context.Context, role experts.Role, r experts.MessageRequest, caller workitems.Attribution) (experts.MessageResponse, error) {
	if !experts.ValidRole(role) {
		return experts.MessageResponse{}, workitems.ErrInvalid
	}
	if err := experts.ValidateMessage(r); err != nil {
		return experts.MessageResponse{}, err
	}
	item, err := s.callerItem(ctx, caller)
	if err != nil {
		return experts.MessageResponse{}, err
	}
	if item.Status != workitems.StatusOpen || item.CancellationRequested {
		return experts.MessageResponse{}, workitems.ErrInvalid
	}
	responseID := uuid.NewString()
	handle, err := s.Client.UpdateWorkflow(ctx, client.UpdateWorkflowOptions{WorkflowID: workflowID(item.ID), UpdateName: messageExpertUpdate, UpdateID: responseID, Args: []any{role, r, caller, responseID}, WaitForStage: client.WorkflowUpdateStageCompleted})
	if err != nil {
		return experts.MessageResponse{}, classifyError(err)
	}
	var result experts.MessageResponse
	if err := handle.Get(ctx, &result); err != nil {
		return result, classifyError(err)
	}
	return result, nil
}

// GetExpertResponse retrieves exactly the selected task's status and answer.
// It does not persist transcripts, start new work, or mutate ticket business state.
func (s *Service) GetExpertResponse(ctx context.Context, role experts.Role, r experts.ResponseRequest, caller workitems.Attribution) (experts.Response, error) {
	if !experts.ValidRole(role) {
		return experts.Response{}, workitems.ErrInvalid
	}
	if err := experts.ValidateResponse(r); err != nil {
		return experts.Response{}, err
	}
	item, err := s.callerItem(ctx, caller)
	if err != nil {
		return experts.Response{}, err
	}
	value, err := s.Client.QueryWorkflow(ctx, workflowID(item.ID), "", expertResponseQuery, role, r.RequestID)
	if err != nil {
		return experts.Response{}, classifyError(err)
	}
	var result expertResponse
	if err := value.Get(&result); err != nil {
		return experts.Response{}, classifyError(err)
	}
	if result.Status == "" {
		return experts.Response{}, fmt.Errorf("response does not belong to this expert on this work item: %w", workitems.ErrInvalid)
	}
	if result.Ref.TaskID == "" {
		return experts.Response{Status: result.Status, Error: result.Error}, nil
	}
	snapshot, err := s.Remote.Task(ctx, kagent.TaskRequest{Target: result.Target, WorkItemID: item.ID, Ref: result.Ref})
	if err != nil {
		return experts.Response{}, classifyError(err)
	}
	return experts.Response{Status: snapshot.Status, Response: string(snapshot.Result)}, nil
}

// classifyError preserves unexpected causes for the transport that owns logging
// and public error translation. Expected domain errors retain their classification.
func classifyError(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var missing *serviceerror.NotFound
	if errors.As(err, &missing) {
		return workitems.ErrNotFound
	}
	var app *temporal.ApplicationError
	if errors.As(err, &app) && app.Type() == invalidRequestType {
		return fmt.Errorf("request was not accepted: %w", workitems.ErrInvalid)
	}
	return fmt.Errorf("coordination request failed: %w", errors.Join(workitems.ErrUnavailable, err))
}

// Registry is the registration surface shared by workers and SDK test environments.
type Registry interface {
	RegisterWorkflowWithOptions(any, workflow.RegisterOptions)
	RegisterActivityWithOptions(any, activity.RegisterOptions)
}

// Register installs the work-item workflow and its dispatch activity.
func Register(reg Registry, remote Remote, webhooks *kagent.ResponseWebhooks) {
	activities := &Activities{Remote: remote, Webhooks: webhooks}
	reg.RegisterWorkflowWithOptions(WorkItemWorkflow, workflow.RegisterOptions{Name: workflowName})
	reg.RegisterActivityWithOptions(activities.CreateExpertSession, activity.RegisterOptions{Name: createExpertSessionActivity})
	reg.RegisterActivityWithOptions(activities.Send, activity.RegisterOptions{Name: sendActivity})
	reg.RegisterActivityWithOptions(activities.CancelRequests, activity.RegisterOptions{Name: cancelRequestsActivity})
	reg.RegisterActivityWithOptions(activities.DeliverResponseNotice, activity.RegisterOptions{Name: deliverResponseNoticeActivity})
}
