// Package kagent translates Briquettes invocations to the public A2A contract.
package kagent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient"
	"github.com/kagent-dev/kagent/go/api/client"
	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/experts"
)

const (
	taskIDLogKey    = "task_id"
	sessionIDLogKey = "session_id"

	// Lifecycle mutations execute inline; guest output records can reach 10 MiB
	// before tool pagination. Keep these budgets separate from A2A limits.
	sandboxAPITimeout       = 2 * time.Minute
	sandboxWireMessageLimit = 16 << 20
	requestTimeout          = 15 * time.Second
	responseLimit           = 1024 * 1024
	taskHistoryLength       = 1
)

// SendRequest sends a foreman-supplied message. MessageID correlates the dispatch
// and identifies the A2A input; SessionID continues an existing conversation.
// TaskID targets an existing nonterminal task. RequestID retains webhook routing
// independently of the per-send MessageID. ResponseWebhookURL registers notifications.
type SendRequest struct {
	Target                                    config.AgentRef
	WorkItemID, MessageID, Message, SessionID string
	TaskID, RequestID                         string
	ResponseWebhookURL                        string
}

// TaskRef contains provider identities returned when a message is accepted.
type TaskRef struct{ TaskID, SessionID string }

// TaskRequest fetches one accepted task, using retained references for routing.
type TaskRequest struct {
	Target     config.AgentRef
	WorkItemID string
	Ref        TaskRef
}

// TaskSnapshot contains normalized status and the task's available answer.
// Result is free-form content, not an application mutation or JSON contract.
type TaskSnapshot struct {
	Status string
	Result []byte
}

// Client adapts the official kagent gateway client to Briquettes's agent boundary.
// It owns the gateway connection and must be closed by its creator.
type Client struct {
	gateway      *client.GatewayClientSet
	api          *client.APIClientSet
	sandboxTools []byte
}

// Option configures dependencies owned by a Client.
type Option func(*Client)

// WithSandboxTools supplies the helper executable installed into newly prepared
// sandboxes. The client retains its own copy; the binary must match the guest platform.
func WithSandboxTools(binary []byte) Option {
	return func(c *Client) { c.sandboxTools = append([]byte(nil), binary...) }
}

// New constructs a client for a kagent gateway base URL.
// The returned client is owned by the caller, which must call Close.
func New(base string, options ...Option) (*Client, error) {
	gateway, err := client.NewGateway(base, client.WithGRPCTimeout(requestTimeout), client.WithGRPCMaxMessageSize(responseLimit))
	if err != nil {
		return nil, err
	}
	api, err := client.NewAPI(base, client.WithGRPCTimeout(sandboxAPITimeout), client.WithGRPCMaxMessageSize(sandboxWireMessageLimit))
	if err != nil {
		_ = gateway.Close()
		return nil, err
	}
	c := &Client{gateway: gateway, api: api}
	for _, option := range options {
		option(c)
	}
	return c, nil
}

// Close releases the gateway connection owned by c.
func (c *Client) Close() error { return errors.Join(c.gateway.Close(), c.api.Close()) }

func (c *Client) connect(ctx context.Context, t config.AgentRef) (*a2aclient.Client, error) {
	return c.gateway.A2A.ForAgent(ctx, &apiv1.ResourceReference{Namespace: t.Namespace, Name: t.Name})
}

// Send requests immediate acceptance of one A2A task for later retrieval.
// It returns durable provider references without waiting for agent execution.
// It does not retry uncertain sends and rejects changed conversation identities.
func (c *Client) Send(ctx context.Context, r SendRequest) (TaskRef, error) {
	agentClient, err := c.connect(ctx, r.Target)
	if err != nil {
		return TaskRef{}, err
	}
	defer agentClient.Destroy()
	message := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart(r.Message))
	message.ID = r.MessageID
	message.ContextID = r.SessionID
	message.TaskID = a2a.TaskID(r.TaskID)
	if r.TaskID != "" {
		task, err := agentClient.GetTask(ctx, &a2a.GetTaskRequest{ID: a2a.TaskID(r.TaskID)})
		if err != nil {
			return TaskRef{}, fmt.Errorf("check continuation task: %w", err)
		}
		switch task.Status.State {
		case a2a.TaskStateSubmitted, a2a.TaskStateWorking, a2a.TaskStateInputRequired, a2a.TaskStateAuthRequired:
		default:
			return TaskRef{}, fmt.Errorf("task state does not permit continuation: %w", a2a.ErrInvalidRequest)
		}
		if task.ContextID != r.SessionID || string(task.ID) != r.TaskID {
			return TaskRef{}, fmt.Errorf("task cannot be continued: %w", a2a.ErrInvalidRequest)
		}
	}
	send := &a2a.SendMessageConfig{ReturnImmediately: true}
	if r.ResponseWebhookURL != "" {
		send.PushConfig = &a2a.PushConfig{URL: r.ResponseWebhookURL}
	}
	response, err := agentClient.SendMessage(ctx, &a2a.SendMessageRequest{Message: message, Config: send})
	if err != nil {
		return TaskRef{}, fmt.Errorf("send agent input: %w", err)
	}
	task, ok := response.(*a2a.Task)
	if !ok || task.ID == "" || task.ContextID == "" {
		return TaskRef{}, fmt.Errorf("agent did not return a durable task")
	}
	if r.TaskID != "" && string(task.ID) != r.TaskID {
		return TaskRef{}, fmt.Errorf("agent changed task identity")
	}
	if r.SessionID != "" && task.ContextID != r.SessionID {
		return TaskRef{}, fmt.Errorf("agent changed conversation identity")
	}
	slog.InfoContext(ctx, "agent input accepted", "work_item_id", r.WorkItemID, taskIDLogKey, task.ID, sessionIDLogKey, task.ContextID)
	return TaskRef{TaskID: string(task.ID), SessionID: task.ContextID}, nil
}

// Task fetches one task and checks its stored task and conversation identities.
// It returns pending state without an answer while work is active. Terminal
// failures are returned as domain statuses, while transport failures are errors.
func (c *Client) Task(ctx context.Context, r TaskRequest) (TaskSnapshot, error) {
	agentClient, err := c.connect(ctx, r.Target)
	if err != nil {
		return TaskSnapshot{}, err
	}
	defer agentClient.Destroy()
	historyLength := taskHistoryLength
	task, err := agentClient.GetTask(ctx, &a2a.GetTaskRequest{ID: a2a.TaskID(r.Ref.TaskID), HistoryLength: &historyLength})
	if err != nil {
		return TaskSnapshot{}, fmt.Errorf("fetch agent task: %w", err)
	}
	if task.ID != a2a.TaskID(r.Ref.TaskID) || task.ContextID != r.Ref.SessionID {
		return TaskSnapshot{}, fmt.Errorf("agent task identity mismatch")
	}
	snapshot := TaskSnapshot{}
	switch task.Status.State {
	case a2a.TaskStateSubmitted, a2a.TaskStateWorking:
		snapshot.Status = experts.StatusPending
		return snapshot, nil
	case a2a.TaskStateCompleted:
		snapshot.Status = experts.StatusCompleted
	case a2a.TaskStateFailed:
		snapshot.Status = experts.StatusFailed
	case a2a.TaskStateCanceled:
		snapshot.Status = experts.StatusCanceled
	case a2a.TaskStateRejected:
		snapshot.Status = experts.StatusRejected
	case a2a.TaskStateInputRequired:
		snapshot.Status = experts.StatusNeedsInput
	case a2a.TaskStateAuthRequired:
		snapshot.Status = experts.StatusNeedsAuthentication
	default:
		return TaskSnapshot{}, fmt.Errorf("agent task has an unknown state")
	}
	snapshot.Result, err = resultFromTask(task)
	if err != nil && snapshot.Status == experts.StatusCompleted {
		return TaskSnapshot{}, err
	}
	return snapshot, nil
}
