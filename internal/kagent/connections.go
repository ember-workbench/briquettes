// Package kagent owns shared SDK connections and classifies provider errors.
package kagent

import (
	"errors"
	"time"

	"github.com/kagent-dev/kagent/go/api/client"
)

const (
	// Lifecycle mutations execute inline; guest output records can reach 10 MiB
	// before tool pagination. Keep these budgets separate from A2A limits.
	controlAPITimeout            = 2 * time.Minute
	controlWireMessageLimit      = 16 << 20
	requestTimeout               = 15 * time.Second
	conversationWireMessageLimit = 16 << 20
)

// Connections owns the control API and agent gateway connections.
// Adapters borrow individual clients until the caller closes Connections.
type Connections struct {
	gateway *client.GatewayClientSet
	api     *client.APIClientSet
}

// NewControlAPI opens the control plane without an agent gateway. The caller closes it.
func NewControlAPI(base string) (*client.APIClientSet, error) {
	return client.NewAPI(base, client.WithGRPCTimeout(controlAPITimeout), client.WithGRPCMaxMessageSize(controlWireMessageLimit))
}

// NewConnections opens both endpoints. Close them after stopping all users.
func NewConnections(base string) (*Connections, error) {
	gateway, err := client.NewGateway(base, client.WithGRPCTimeout(requestTimeout), client.WithGRPCMaxMessageSize(conversationWireMessageLimit))
	if err != nil {
		return nil, err
	}
	api, err := NewControlAPI(base)
	if err != nil {
		_ = gateway.Close()
		return nil, err
	}
	return &Connections{gateway: gateway, api: api}, nil
}

// A2A provides access to agents and their existing sessions.
func (c *Connections) A2A() *client.A2AClient { return c.gateway.A2A }

// Sessions provides session creation and lookup.
func (c *Connections) Sessions() *client.SessionClient { return c.api.Session }

// Sandboxes provides sandbox lifecycle and guest operations.
func (c *Connections) Sandboxes() *client.SandboxClient { return c.api.Sandbox }

// Close releases both connections and reports any shutdown errors.
func (c *Connections) Close() error { return errors.Join(c.gateway.Close(), c.api.Close()) }
