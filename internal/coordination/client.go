package coordination

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

const workflowIDPrefix = "briquettes-work-item-"

// Service translates application operations into durable Temporal workflows,
// queries, and callback signals. The composition root owns Client's lifetime;
// Config must remain immutable while the service handles submissions.
type Service struct {
	Client          client.Client
	Config          *config.Config
	CallbackBaseURL string
}

func workflowID(id string) string { return workflowIDPrefix + id }

// Submit resolves repository configuration, allocates a work-item ID, and starts
// an independent workflow with captured agent bindings. It returns after Temporal
// accepts the workflow, without waiting for agents to complete.
func (s *Service) Submit(ctx context.Context, submission workitems.Submission) (string, error) {
	item, err := s.Config.Resolve(submission)
	if err != nil {
		return "", err
	}
	item.ID = uuid.NewString()
	agents := make(map[string]config.AgentRef, len(s.Config.Agents))
	for name, ref := range s.Config.Agents {
		agents[name] = ref
	}
	_, err = s.Client.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: workflowID(item.ID), TaskQueue: TaskQueue}, workflowName, Input{Item: item, Foreman: s.Config.Foreman, Agents: agents, CallbackBaseURL: s.CallbackBaseURL})
	if err != nil {
		return "", publicError(ctx, err)
	}
	slog.InfoContext(ctx, "work item accepted", logging.WorkItemID, item.ID)
	return item.ID, nil
}

// Get queries the public work-item state without exposing provider bookkeeping.
// Reads of closed workflows remain subject to Temporal history retention.
// Invalid or missing IDs return workitems.ErrNotFound.
func (s *Service) Get(ctx context.Context, id string) (workitems.WorkItem, error) {
	if !workitems.ValidID(id) {
		return workitems.WorkItem{}, workitems.ErrNotFound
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

// Notify signals the workflow with a callback hint for an invocation.
// The workflow verifies correlation and fetches the authoritative task separately.
// Notifications for an existing closed workflow are acknowledged without effect.
func (s *Service) Notify(ctx context.Context, id string, n Notification) error {
	if !workitems.ValidID(id) || !workitems.ValidID(n.InvocationID) || n.TaskID == "" || n.ContextID == "" {
		return workitems.ErrInvalid
	}
	err := s.Client.SignalWorkflow(ctx, workflowID(id), "", callbackSignal, n)
	if err == nil {
		return nil
	}
	var notFound *serviceerror.NotFound
	if errors.As(err, &notFound) {
		description, describeErr := s.Client.DescribeWorkflowExecution(ctx, workflowID(id), "")
		if describeErr == nil && description.WorkflowExecutionInfo.Status != enums.WORKFLOW_EXECUTION_STATUS_RUNNING {
			return nil
		}
	}
	return publicError(ctx, err)
}

func publicError(ctx context.Context, err error) error {
	var notFound *serviceerror.NotFound
	if errors.As(err, &notFound) {
		return workitems.ErrNotFound
	}
	var app *temporal.ApplicationError
	if errors.As(err, &app) && app.Type() == invalidRequestType {
		return fmt.Errorf("request was not accepted: %w", workitems.ErrInvalid)
	}
	slog.ErrorContext(ctx, "coordination request failed", logging.Error, err)
	return workitems.ErrUnavailable
}

// Registry is the registration surface shared by Temporal workers and test environments.
type Registry interface {
	// RegisterWorkflowWithOptions binds the workflow implementation to its durable name.
	RegisterWorkflowWithOptions(any, workflow.RegisterOptions)
	// RegisterActivityWithOptions binds an activity implementation to its durable name.
	RegisterActivityWithOptions(any, activity.RegisterOptions)
}

// Register installs the work-item workflow and its network activities using
// the same durable names in production, workflow tests, and live smoke tests.
// The caller owns remote and any connections it holds.
func Register(reg Registry, remote Remote) {
	reg.RegisterWorkflowWithOptions(Workflow, workflow.RegisterOptions{Name: workflowName})
	activities := &Activities{Remote: remote}
	reg.RegisterActivityWithOptions(activities.Prepare, activity.RegisterOptions{Name: prepareActivity})
	reg.RegisterActivityWithOptions(activities.Send, activity.RegisterOptions{Name: sendActivity})
	reg.RegisterActivityWithOptions(activities.Task, activity.RegisterOptions{Name: taskActivity})
}
