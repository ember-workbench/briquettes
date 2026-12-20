package delegations

import (
	"context"

	"github.com/ember-workbench/briquettes/internal/jobs"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

// PendingDispatch captures ordering and recovery state before a provider call.
type PendingDispatch struct {
	Next, Sending, Open bool
	Session, ProviderID string
}

// Assignments verifies callers against the saved foreman.
type Assignments interface {
	AuthorizeForeman(context.Context, workitems.ID) error
}

// Binder records a session in the caller’s transaction.
type Binder interface {
	BindExpert(context.Context, workitems.ID, workitems.Allocation, string) error
}

// Repository stores delegations and dispatch checkpoints. Writes require
// the transaction context for the affected work item.
type Repository interface {
	GetDelegation(context.Context, workitems.ID, ID) (Delegation, error)
	GetDispatch(context.Context, jobs.Dispatch) (PendingDispatch, error)
	CreateDelegation(context.Context, workitems.ID, ID, string) error
	CreateDispatch(context.Context, workitems.ID, ID, string, string) error
	UpdateDispatchSending(context.Context, workitems.ID, ID, string, bool) error
	DeleteDispatch(context.Context, workitems.ID, ID, string) (bool, error)
	UpdateDelegationStatus(context.Context, workitems.ID, ID, Delegation) error
	RecordExpertResponseEvent(context.Context, workitems.ID, ExpertResponseEvent) (EventID, error)
	GetExpertResponseEvent(context.Context, EventID) (StoredExpertResponseEvent, error)
	MarkExpertResponseEventProcessed(context.Context, EventID) (bool, error)
}

// Transactions serializes mutations under the item lock. Participants use
// the returned context. The owner defers Rollback and commits on success.
type Transactions interface {
	BeginWorkItem(context.Context, workitems.ID) (context.Context, bool, error)
	Commit(context.Context) error
	Rollback(context.Context)
}
