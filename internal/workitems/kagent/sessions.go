// Package kagent allocates conversations for retained work item assignments.
package kagent

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/kagent-dev/kagent/go/api/client"
	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"

	"github.com/ember-workbench/briquettes/internal/agents"
	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/workitems"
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
func (c *Sessions) CreateSession(ctx context.Context, target config.AgentRef, requestID string) (workitems.Allocation, error) {
	v, err := c.sessions.CreateSession(ctx, &apiv1.CreateSessionRequest{RequestId: requestID, Agent: &apiv1.ResourceReference{Namespace: c.namespace, Name: target.Name}})
	if err != nil {
		return workitems.Allocation{}, err
	}
	session := v.GetSession()
	id, err := uuid.Parse(session.GetAgent().GetUid())
	if err != nil {
		return workitems.Allocation{}, fmt.Errorf("parse session Agent UID: %w", err)
	}
	return workitems.Allocation{
		SessionID:        session.GetId(),
		AgentID:          agents.ID(id),
		PreparedRevision: session.GetPreparedRevision(),
	}, nil
}
