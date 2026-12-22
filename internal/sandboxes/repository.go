package sandboxes

import (
	"context"
	"time"

	"github.com/ember-workbench/briquettes/internal/workitems"
)

// Assignments verifies the requesting Foreman on the retained team.
type Assignments interface {
	AuthorizeForeman(context.Context, workitems.ID) error
}

// Lifecycle reads and updates status under the work item lock.
type Lifecycle interface {
	GetStatus(context.Context, workitems.ID) (Summary, string, error)
	UpdateStatus(context.Context, workitems.ID, Summary) error
}

// Store resolves sandbox access and persists lifecycle transitions.
type Store interface {
	Create(context.Context, workitems.ID, workitems.SandboxTemplateBinding) error
	Lifecycle
	GetBySession(context.Context, string) (Binding, error)
}

// Checkpoints persists worker progress across retries and replicas.
type Checkpoints interface {
	GetPreparation(context.Context, workitems.ID) (Preparation, error)
	UpdateProvider(context.Context, workitems.ID, RuntimeSandbox, bool) (bool, error)
	UpdateCloneProcess(context.Context, workitems.ID, string) (bool, error)
	Lifecycle
	UpdateDeletionDeadline(context.Context, workitems.ID, time.Time) (Deletion, error)
	UpdateDeletionStatus(context.Context, workitems.ID, Summary) error
}

// Preparation records the durable clone checkpoint and source.
type Preparation struct {
	Summary
	Template            string
	TemplateArchived    bool
	ID                  ProviderID
	Process, BaseBranch string
	RepositoryID        string
	CloneStarted        bool
}

// Deletion records the cleanup target and deadline across retries.
type Deletion struct {
	Status         string
	ID             ProviderID
	DeleteDeadline time.Time
}

// Transactions serializes mutations under the item lock. Participants use
// the returned context. The owner defers Rollback and commits on success.
type Transactions interface {
	BeginWorkItem(context.Context, workitems.ID) (context.Context, bool, error)
	Commit(context.Context) error
	Rollback(context.Context)
}
