// Package kagent translates Briquettes invocations to the public A2A contract.
package kagent

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient"
	"github.com/a2aproject/a2a-go/v2/a2aclient/agentcard"
	"github.com/kagent-dev/kagent/go/api/client"
	"github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/logging"
)

const (
	agentCardPath   = "/agents/%s/%s/.well-known/agent-card.json"
	agentLogKey     = "agent"
	taskIDLogKey    = "task_id"
	sessionIDLogKey = "session_id"

	requestTimeout = 15 * time.Second
	responseLimit  = 1024 * 1024
)

type AgentOption struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}
type SendRequest struct {
	Target                                                    config.AgentRef
	WorkItemID, InvocationID, Message, ContextID, CallbackURL string
}
type TaskRef struct{ TaskID, ContextID string }
type TaskRequest struct {
	Target                   config.AgentRef
	WorkItemID, InvocationID string
	Ref                      TaskRef
}
type TaskSnapshot struct {
	Done   bool
	Result []byte
}

type Client struct {
	gateway *client.GatewayClientSet
	base    string
	http    *http.Client
}

func New(base string) (*Client, error) {
	gateway, err := client.NewGateway(base, client.WithGRPCTimeout(requestTimeout), client.WithGRPCMaxMessageSize(responseLimit))
	if err != nil {
		return nil, err
	}
	return &Client{gateway: gateway, base: strings.TrimRight(base, "/"), http: &http.Client{Timeout: requestTimeout, Transport: boundedTransport{http.DefaultTransport}}}, nil
}

func (c *Client) Close() error { return c.gateway.Close() }

func (c *Client) Card(ctx context.Context, name string, target config.AgentRef) (AgentOption, error) {
	slog.DebugContext(ctx, "fetching agent card", agentLogKey, name)
	// kagent v1 cards have no skills. A2A v2.7's gRPC card converter rejects
	// that empty repeated field, so use the official HTTP card resolver.
	endpoint := c.base + fmt.Sprintf(agentCardPath, url.PathEscape(target.Namespace), url.PathEscape(target.Name))
	card, err := agentcard.NewResolver(c.http).Resolve(ctx, endpoint)
	if err != nil {
		return AgentOption{}, fmt.Errorf("fetch agent card: %w", err)
	}
	if card.Name == "" || !card.Capabilities.PushNotifications {
		return AgentOption{}, fmt.Errorf("agent requires a name and push-notification capability")
	}
	return AgentOption{Name: name, Description: card.Description}, nil
}

type boundedTransport struct{ base http.RoundTripper }

func (t boundedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := t.base.RoundTrip(r)
	if err == nil && response.Body != nil {
		response.Body = http.MaxBytesReader(nil, response.Body, responseLimit)
	}
	return response, err
}

func (c *Client) connect(ctx context.Context, t config.AgentRef) (*a2aclient.Client, error) {
	return c.gateway.A2A.ForAgent(ctx, &apiv1.ResourceReference{Namespace: t.Namespace, Name: t.Name})
}

func (c *Client) Send(ctx context.Context, r SendRequest) (TaskRef, error) {
	agentClient, err := c.connect(ctx, r.Target)
	if err != nil {
		return TaskRef{}, err
	}
	defer agentClient.Destroy()
	message := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart(r.Message))
	message.ID = r.InvocationID
	message.ContextID = r.ContextID
	response, err := agentClient.SendMessage(ctx, &a2a.SendMessageRequest{Message: message, Config: &a2a.SendMessageConfig{ReturnImmediately: true, PushConfig: &a2a.PushConfig{URL: r.CallbackURL}}})
	if err != nil {
		return TaskRef{}, fmt.Errorf("send agent input: %w", err)
	}
	task, ok := response.(*a2a.Task)
	if !ok || task.ID == "" || task.ContextID == "" {
		return TaskRef{}, fmt.Errorf("agent did not return a durable task")
	}
	if r.ContextID != "" && task.ContextID != r.ContextID {
		return TaskRef{}, fmt.Errorf("agent changed conversation identity")
	}
	slog.InfoContext(ctx, "agent input accepted", logging.InvocationID, r.InvocationID, taskIDLogKey, task.ID, sessionIDLogKey, task.ContextID)
	return TaskRef{TaskID: string(task.ID), ContextID: task.ContextID}, nil
}

func (c *Client) Task(ctx context.Context, r TaskRequest) (TaskSnapshot, error) {
	agentClient, err := c.connect(ctx, r.Target)
	if err != nil {
		return TaskSnapshot{}, err
	}
	defer agentClient.Destroy()
	task, err := agentClient.GetTask(ctx, &a2a.GetTaskRequest{ID: a2a.TaskID(r.Ref.TaskID)})
	if err != nil {
		return TaskSnapshot{}, fmt.Errorf("fetch agent task: %w", err)
	}
	if task.ID != a2a.TaskID(r.Ref.TaskID) || task.ContextID != r.Ref.ContextID {
		return TaskSnapshot{}, fmt.Errorf("agent task identity mismatch")
	}
	if task.Status.State == a2a.TaskStateWorking || task.Status.State == a2a.TaskStateSubmitted {
		return TaskSnapshot{}, nil
	}
	if task.Status.State != a2a.TaskStateCompleted {
		return TaskSnapshot{}, fmt.Errorf("agent task did not complete successfully")
	}
	result, err := resultFromTask(task)
	if err != nil {
		return TaskSnapshot{}, err
	}
	return TaskSnapshot{Done: true, Result: result}, nil
}
