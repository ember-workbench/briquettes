// Package actors identifies callers for authorization and durable attribution.
package actors

import "context"

// ID identifies a retained actor independently of external credentials.
type ID int64

// Actor identifies the caller established by authentication. ID is stable within Issuer.
// Agent is present only for a verified agent session.
type Actor struct {
	ID      string
	Name    string
	Issuer  string
	Subject string
	Agent   *AgentSession
}

// AgentSession identifies a conversation and the agent bound to it.
type AgentSession struct {
	SessionID string
	Name      string
}

type actorKey struct{}

// WithActor returns a request context scoped to actor. It replaces any previous identity.
func WithActor(ctx context.Context, actor Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, actor)
}

// FromContext returns the authenticated caller, if present.
func FromContext(ctx context.Context) (Actor, bool) {
	actor, ok := ctx.Value(actorKey{}).(Actor)
	return actor, ok
}
