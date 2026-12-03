package coordination

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"

	"github.com/google/uuid"
	"go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const creationNamespace = "f315e538-4f49-5c79-8ab1-94e1e360c72c"

func creationID(sessionID string) string {
	return uuid.NewSHA1(uuid.MustParse(creationNamespace), []byte(sessionID)).String()
}

// CreateWorkItem binds one ticket to the caller's conversation. Equal creation
// retries return the same item; conflicting fields fail without a second ticket.
func (s *Service) CreateWorkItem(ctx context.Context, r workitems.CreateRequest, caller workitems.Attribution) (string, error) {
	if err := workitems.ValidateCreate(r); err != nil {
		return "", err
	}
	if err := workitems.ValidateSession(caller); err != nil {
		return "", err
	}
	item, err := s.Config.Resolve(workitems.Creation{Title: r.Title, Description: r.Description, Repository: r.Repository})
	if err != nil {
		return "", err
	}
	item.ID = creationID(caller.SessionID)
	item.Caller = caller
	item.Foreman = workitems.Foreman{ActorID: caller.ActorID, SessionID: caller.SessionID}
	item.Experts = map[string]workitems.ExpertSession{}
	var template *config.SandboxTemplateRef
	if configured := s.Config.Repositories[r.Repository].Sandbox; configured != nil {
		copy := *configured
		template = &copy
	}
	_, err = s.Client.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: workflowID(item.ID), TaskQueue: TaskQueue, WorkflowIDReusePolicy: enums.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE, WorkflowExecutionErrorWhenAlreadyStarted: true}, workflowName, WorkItemInput{Item: item, Experts: maps.Clone(s.Config.Experts), SandboxTemplate: template})
	if err != nil {
		var exists *serviceerror.WorkflowExecutionAlreadyStarted
		if !errors.As(err, &exists) {
			return "", publicError(ctx, err)
		}
		previous, err := s.GetWorkItem(ctx, item.ID)
		if err != nil {
			return "", err
		}
		if previous.Title != item.Title || previous.Description != item.Description || previous.Repository != item.Repository || previous.Foreman != item.Foreman {
			return "", fmt.Errorf("conflicting creation input: %w", workitems.ErrInvalid)
		}
	}
	slog.InfoContext(ctx, "work item created", "work_item_id", item.ID, "session_id", caller.SessionID)
	return item.ID, nil
}

// CompleteWorkItem completes only the caller's conversation-bound item and returns
// its full state. Equal retries return retained state, including after closure;
// conflicting summaries and mismatched ownership wrap ErrInvalid.
func (s *Service) CompleteWorkItem(ctx context.Context, r workitems.CompleteRequest, caller workitems.Attribution) (workitems.WorkItem, error) {
	if err := workitems.ValidateSummary(r.Summary); err != nil {
		return workitems.WorkItem{}, err
	}
	if err := workitems.ValidateSession(caller); err != nil {
		return workitems.WorkItem{}, err
	}
	item, err := s.GetConversationWorkItem(ctx, caller)
	if err != nil {
		return item, err
	}
	if item.Completion != nil {
		if item.Completion.Summary != r.Summary {
			return item, workitems.ErrInvalid
		}
		return item, nil
	}
	handle, err := s.Client.UpdateWorkflow(ctx, client.UpdateWorkflowOptions{WorkflowID: workflowID(item.ID), UpdateName: completeWorkItemUpdate, Args: []any{r, caller}, WaitForStage: client.WorkflowUpdateStageCompleted})
	if err != nil {
		var closed *serviceerror.NotFound
		if errors.As(err, &closed) {
			latest, readErr := s.GetConversationWorkItem(ctx, caller)
			if readErr == nil && latest.Completion != nil {
				if latest.Completion.Summary != r.Summary {
					return latest, workitems.ErrInvalid
				}
				return latest, nil
			}
		}
		return item, publicError(ctx, err)
	}
	if err := handle.Get(ctx, &item); err != nil {
		return item, publicError(ctx, err)
	}
	return item, nil
}

// CancelWorkItem requests graceful cancellation of an open item's workflow.
// Acceptance does not establish that provider cleanup has finished. Canceled
// items are idempotent; completed items reject cancellation and retain history.
func (s *Service) CancelWorkItem(ctx context.Context, id string) error {
	item, err := s.GetWorkItem(ctx, id)
	if err != nil {
		return err
	}
	switch item.Status {
	case workitems.StatusCanceled:
		return nil
	case workitems.StatusOpen:
	default:
		return workitems.ErrInvalid
	}
	if item.CancellationRequested {
		return nil
	}
	handle, err := s.Client.UpdateWorkflow(ctx, client.UpdateWorkflowOptions{WorkflowID: workflowID(id), UpdateName: requestCancellationUpdate, WaitForStage: client.WorkflowUpdateStageCompleted})
	if err != nil {
		return publicError(ctx, err)
	}
	if err := handle.Get(ctx, &item); err != nil {
		return publicError(ctx, err)
	}
	if !item.CancellationRequested {
		return workitems.ErrUnavailable
	}
	return nil
}
