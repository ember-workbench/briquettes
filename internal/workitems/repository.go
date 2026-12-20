package workitems

import (
	"context"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/agents"
)

// Actors records attribution in the caller's transaction.
type Actors interface {
	GetOrCreate(context.Context, actors.Actor) (actors.ID, error)
}

// Sandboxes participates in the caller's reservation and closure transactions.
type Sandboxes interface {
	Reserve(context.Context, ID, string) error
	RequestCleanup(context.Context, ID) error
}

// AgentCatalogue resolves the current roster within the caller's transaction.
type AgentCatalogue interface {
	ActiveAgentIDs(context.Context, string, []string) (map[string]agents.ID, error)
}

// Repository persists work items and their frozen assignments.
type Repository interface {
	Create(context.Context, actors.ID, RequestID, WorkItem, string) (bool, error)
	Assign(context.Context, ID, TeamAssignment) error
	GetReservation(context.Context, ID) (WorkItem, error)
	GetByRequest(context.Context, string, string, RequestID) (WorkItem, error)
	UpdateStatus(context.Context, ID, string, string, actors.ID) error
	GetExpert(context.Context, ID, string) (Session, error)
	UpdateSession(context.Context, ID, string, string) error
}

// Transactions serializes mutations under the item lock. Participants use
// the returned context. The owner defers Rollback and commits on success.
type Transactions interface {
	Begin(context.Context) (context.Context, error)
	BeginWorkItem(context.Context, ID) (context.Context, bool, error)
	Commit(context.Context) error
	Rollback(context.Context)
}
