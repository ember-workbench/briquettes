package coordination

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/triage"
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

// GetWorkItem queries current or retained completed ticket state.
func (s *Service) GetWorkItem(ctx context.Context, id string) (workitems.WorkItem, error) {
	if !workitems.ValidID(id) {
		return workitems.WorkItem{}, workitems.ErrInvalid
	}
	value, err := s.Client.QueryWorkflow(ctx, workflowID(id), "", stateQuery)
	if err != nil {
		return workitems.WorkItem{}, publicError(ctx, err)
	}
	var item workitems.WorkItem
	if err := value.Get(&item); err != nil {
		return item, publicError(ctx, err)
	}
	return item, nil
}

func (s *Service) callerItem(ctx context.Context, caller workitems.Attribution) (workitems.WorkItem, error) {
	if err := workitems.ValidateSession(caller); err != nil {
		return workitems.WorkItem{}, err
	}
	item, err := s.GetWorkItem(ctx, creationID(caller.SessionID))
	if errors.Is(err, workitems.ErrNotFound) {
		return item, fmt.Errorf("create a work item before messaging experts: %w", workitems.ErrInvalid)
	}
	return item, err
}

// MessageTriage sends into the owning item's continuing triage conversation.
// The update records accepted references before returning; cancellation stops
// waiting for the update without undoing a dispatch already accepted by kagent.
func (s *Service) SendTriageMessage(ctx context.Context, r triage.MessageRequest, caller workitems.Attribution) (triage.MessageResponse, error) {
	if err := triage.ValidateMessage(r); err != nil {
		return triage.MessageResponse{}, err
	}
	item, err := s.callerItem(ctx, caller)
	if err != nil {
		return triage.MessageResponse{}, err
	}
	if item.Status != workitems.StatusOpen {
		return triage.MessageResponse{}, workitems.ErrInvalid
	}
	messageID := uuid.NewString()
	handle, err := s.Client.UpdateWorkflow(ctx, client.UpdateWorkflowOptions{WorkflowID: workflowID(item.ID), UpdateName: messageTriageUpdate, UpdateID: messageID, Args: []any{r, caller, messageID}, WaitForStage: client.WorkflowUpdateStageCompleted})
	if err != nil {
		return triage.MessageResponse{}, publicError(ctx, err)
	}
	var result triage.MessageResponse
	if err := handle.Get(ctx, &result); err != nil {
		return result, publicError(ctx, err)
	}
	return result, nil
}

// GetTriageResponse retrieves exactly the selected task's status and answer.
// It does not persist transcripts, start new work, or mutate ticket business state.
func (s *Service) GetTriageResponse(ctx context.Context, r triage.ResponseRequest, caller workitems.Attribution) (triage.Response, error) {
	if err := triage.ValidateResponse(r); err != nil {
		return triage.Response{}, err
	}
	item, err := s.callerItem(ctx, caller)
	if err != nil {
		return triage.Response{}, err
	}
	session := item.Experts[workitems.TriageExpert]
	for _, task := range session.Tasks {
		if task.TaskID != r.ResponseID {
			continue
		}
		binding, err := s.Client.QueryWorkflow(ctx, workflowID(item.ID), "", triageBindingQuery)
		if err != nil {
			return triage.Response{}, publicError(ctx, err)
		}
		var target config.AgentRef
		if err := binding.Get(&target); err != nil {
			return triage.Response{}, publicError(ctx, err)
		}
		snapshot, err := s.Remote.Task(ctx, kagent.TaskRequest{Target: target, WorkItemID: item.ID, Ref: kagent.TaskRef{TaskID: task.TaskID, SessionID: session.SessionID}})
		if err != nil {
			return triage.Response{}, publicError(ctx, err)
		}
		return triage.Response{Status: snapshot.Status, Response: string(snapshot.Result)}, nil
	}
	return triage.Response{}, fmt.Errorf("response does not belong to this work item: %w", workitems.ErrInvalid)
}

func publicError(ctx context.Context, err error) error {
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
	slog.ErrorContext(ctx, "coordination request failed", "error", err)
	return workitems.ErrUnavailable
}

// Registry is the registration surface shared by workers and SDK test environments.
type Registry interface {
	RegisterWorkflowWithOptions(any, workflow.RegisterOptions)
	RegisterActivityWithOptions(any, activity.RegisterOptions)
}

// Register installs the work-item workflow and its dispatch activity.
func Register(reg Registry, remote Remote) {
	reg.RegisterWorkflowWithOptions(WorkItemWorkflow, workflow.RegisterOptions{Name: workflowName})
	reg.RegisterActivityWithOptions((&Activities{Remote: remote}).Send, activity.RegisterOptions{Name: sendActivity})
}
