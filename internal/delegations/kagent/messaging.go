// Package kagent delivers delegations and reads provider task outcomes.
package kagent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient"
	"github.com/kagent-dev/kagent/go/api/client"
	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/delegations"
	provider "github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/logging"
)

const (
	responseLimit     = 1024 * 1024
	taskHistoryLength = 1
)

// Messaging sends expert requests and reads responses through the agent gateway.
type Messaging struct {
	namespace string
	agents    *client.A2AClient
}

// NewMessaging borrows the caller's gateway client.
func NewMessaging(namespace string, agents *client.A2AClient) *Messaging {
	return &Messaging{namespace: namespace, agents: agents}
}

// DispatchBusy reports a provider rejection that permits another dispatch attempt.
func (c *Messaging) DispatchBusy(err error) bool { return provider.DispatchBusy(err) }

// DispatchRejected reports an explicit protocol rejection before acceptance.
func (c *Messaging) DispatchRejected(err error) bool {
	return errors.Is(err, a2a.ErrInvalidRequest) || errors.Is(err, a2a.ErrInvalidParams) ||
		errors.Is(err, a2a.ErrUnsupportedOperation) || errors.Is(err, a2a.ErrPushNotificationNotSupported) ||
		errors.Is(err, a2a.ErrTaskNotFound) || errors.Is(err, a2a.ErrUnauthenticated) || errors.Is(err, a2a.ErrUnauthorized)
}

func (c *Messaging) connect(ctx context.Context, t config.AgentRef) (*a2aclient.Client, error) {
	return c.agents.ForAgent(ctx, &apiv1.ResourceReference{Namespace: c.namespace, Name: t.Name})
}

// Send requests immediate acceptance of one A2A task for later retrieval.
// It returns durable provider references without waiting for agent execution.
// It does not retry uncertain sends and rejects changed conversation identities.
func (c *Messaging) Send(ctx context.Context, r delegations.SendRequest) (delegations.TaskRef, error) {
	agentClient, err := c.connect(ctx, r.Target)
	if err != nil {
		return delegations.TaskRef{}, err
	}
	defer agentClient.Destroy()
	message := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart(r.Message))
	message.ID = r.MessageID
	message.ContextID = r.SessionID
	message.TaskID = a2a.TaskID(r.TaskID)
	if err := checkDelegationContinuation(ctx, agentClient, r); err != nil {
		return delegations.TaskRef{}, err
	}
	send := &a2a.SendMessageConfig{ReturnImmediately: true}
	if r.ResponseWebhookURL != "" {
		send.PushConfig = &a2a.PushConfig{URL: r.ResponseWebhookURL}
	}
	response, err := agentClient.SendMessage(ctx, &a2a.SendMessageRequest{Message: message, Config: send})
	if err != nil {
		return delegations.TaskRef{}, fmt.Errorf("send agent input: %w", err)
	}
	ref, err := acceptedTaskRef(response, r)
	if err != nil {
		return delegations.TaskRef{}, err
	}
	slog.InfoContext(ctx, "agent input accepted", logging.WorkItemID, r.WorkItemID, logging.TaskID, a2a.TaskID(ref.TaskID), logging.SessionID, ref.SessionID)
	return ref, nil
}

func checkDelegationContinuation(ctx context.Context, agentClient *a2aclient.Client, r delegations.SendRequest) error {
	if r.TaskID == "" {
		return nil
	}
	task, err := agentClient.GetTask(ctx, &a2a.GetTaskRequest{ID: a2a.TaskID(r.TaskID)})
	if err != nil {
		return fmt.Errorf("check continuation task: %w", err)
	}
	switch task.Status.State {
	case a2a.TaskStateSubmitted, a2a.TaskStateWorking, a2a.TaskStateInputRequired, a2a.TaskStateAuthRequired:
	default:
		return fmt.Errorf("task state does not permit continuation: %w", a2a.ErrInvalidRequest)
	}
	if task.ContextID != r.SessionID || string(task.ID) != r.TaskID {
		return fmt.Errorf("task cannot be continued: %w", a2a.ErrInvalidRequest)
	}
	return nil
}

func acceptedTaskRef(response a2a.SendMessageResult, r delegations.SendRequest) (delegations.TaskRef, error) {
	task, ok := response.(*a2a.Task)
	if !ok || task == nil || task.ID == "" || task.ContextID == "" {
		return delegations.TaskRef{}, fmt.Errorf("agent did not return a durable task")
	}
	if r.TaskID != "" && string(task.ID) != r.TaskID {
		return delegations.TaskRef{}, fmt.Errorf("agent changed task identity")
	}
	if r.SessionID != "" && task.ContextID != r.SessionID {
		return delegations.TaskRef{}, fmt.Errorf("agent changed conversation identity")
	}
	return delegations.TaskRef{TaskID: string(task.ID), SessionID: task.ContextID}, nil
}

// Task fetches one task and checks its stored task and conversation identities.
// It returns pending state without an answer while work is active. Terminal
// failures are returned as domain statuses, while transport failures are errors.
func (c *Messaging) Task(ctx context.Context, r delegations.TaskRequest) (delegations.TaskSnapshot, error) {
	agentClient, err := c.connect(ctx, r.Target)
	if err != nil {
		return delegations.TaskSnapshot{}, err
	}
	defer agentClient.Destroy()
	historyLength := taskHistoryLength
	task, err := agentClient.GetTask(ctx, &a2a.GetTaskRequest{ID: a2a.TaskID(r.Ref.TaskID), HistoryLength: &historyLength})
	if err != nil {
		return delegations.TaskSnapshot{}, fmt.Errorf("fetch agent task: %w", err)
	}
	if task.ID != a2a.TaskID(r.Ref.TaskID) || task.ContextID != r.Ref.SessionID {
		return delegations.TaskSnapshot{}, fmt.Errorf("agent task identity mismatch")
	}
	snapshot := delegations.TaskSnapshot{}
	switch task.Status.State {
	case a2a.TaskStateSubmitted, a2a.TaskStateWorking:
		snapshot.Status = delegations.StatusPending
		return snapshot, nil
	case a2a.TaskStateCompleted:
		snapshot.Status = delegations.StatusCompleted
	case a2a.TaskStateFailed:
		snapshot.Status = delegations.StatusFailed
	case a2a.TaskStateCanceled:
		snapshot.Status = delegations.StatusCanceled
	case a2a.TaskStateRejected:
		snapshot.Status = delegations.StatusRejected
	case a2a.TaskStateInputRequired:
		snapshot.Status = delegations.StatusNeedsInput
	case a2a.TaskStateAuthRequired:
		snapshot.Status = delegations.StatusNeedsAuthentication
	default:
		return delegations.TaskSnapshot{}, fmt.Errorf("agent task has an unknown state")
	}
	snapshot.Result, err = resultFromTask(task)
	if err != nil && snapshot.Status == delegations.StatusCompleted {
		return delegations.TaskSnapshot{}, err
	}
	return snapshot, nil
}
