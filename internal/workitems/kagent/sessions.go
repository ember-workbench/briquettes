// Package kagent allocates conversations for retained work item assignments.
package kagent

import (
	"context"
	"fmt"

	"github.com/kagent-dev/kagent/go/api/client"
	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"

	"github.com/ember-workbench/briquettes/internal/config"
)

// Sessions creates foreman and expert conversations in one namespace.
type Sessions struct {
	namespace string
	sessions  *client.SessionClient
}

// NewSessions borrows the caller's session client.
func NewSessions(namespace string, sessions *client.SessionClient) *Sessions {
	return &Sessions{namespace: namespace, sessions: sessions}
}

// CreateSession creates a continuing agent conversation before its first dispatch.
// Equal request IDs and inputs permit idempotent recovery of an uncertain creation.
func (c *Sessions) CreateSession(ctx context.Context, target config.AgentRef, requestID string) (string, error) {
	v, err := c.sessions.CreateSession(ctx, &apiv1.CreateSessionRequest{RequestId: requestID, Agent: &apiv1.ResourceReference{Namespace: c.namespace, Name: target.Name}})
	if err != nil {
		return "", err
	}
	if v.GetSession().GetId() == "" {
		return "", fmt.Errorf("session creation returned no identity")
	}
	return v.GetSession().GetId(), nil
}
