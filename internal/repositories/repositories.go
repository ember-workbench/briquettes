// Package repositories manages discovered repository identities.
package repositories

import (
	"context"

	"github.com/google/uuid"

	"github.com/ember-workbench/briquettes/internal/agents"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/teams"
)

// Repository is metadata from the GitHub App installation.
type Repository struct {
	ID, Name, URL, DefaultBranch string
	Archived, Available          bool
	TeamID                       *uuid.UUID
	TeamName                     string
	AssignmentVersion            int64
	SandboxTemplateID            *uuid.UUID
	SandboxTemplateName          string
	SandboxTemplateReadiness     agents.Readiness
	SandboxTemplateArchived      bool
}

// Source reads installation metadata.
type Source interface {
	List(context.Context) ([]Repository, error)
}

// Store publishes a complete installation snapshot in its caller's transaction.
type Store interface {
	LockSync(context.Context) error
	Replace(context.Context, []Repository) error
}

// Transactions supplies the repository command transaction scope.
type Transactions interface {
	Begin(context.Context) (context.Context, error)
	Commit(context.Context) error
	Rollback(context.Context)
}

// Synchronizer updates the catalogue after a complete successful scan.
type Synchronizer struct {
	source Source
	store  Store
	tx     Transactions
}

// NewSynchronizer uses the supplied source, store and transaction manager.
func NewSynchronizer(source Source, store Store, tx Transactions) *Synchronizer {
	return &Synchronizer{source: source, store: store, tx: tx}
}

// Sync retains the previous catalogue if discovery or publication fails.
func (s *Synchronizer) Sync(ctx context.Context) error {
	ctx, err := s.tx.Begin(ctx)
	if err != nil {
		return err
	}
	defer s.tx.Rollback(ctx)
	if err := s.store.LockSync(ctx); err != nil {
		return err
	}
	items, err := s.source.List(ctx)
	if err != nil {
		return err
	}
	if err := s.store.Replace(ctx, items); err != nil {
		return err
	}
	return s.tx.Commit(ctx)
}

// Assignment selects the team and sandbox template for future work items.
type Assignment struct {
	TeamID            *uuid.UUID
	SandboxTemplateID *uuid.UUID
}

// Assignments stores repository assignment changes and observations.
type Assignments interface {
	List(context.Context) ([]Repository, error)
	Get(context.Context, string) (Repository, error)
	Assign(context.Context, string, Assignment, int64) error
}

// Teams checks assignment targets under the configuration lock.
type Teams interface {
	Lock(context.Context) error
	Get(context.Context, uuid.UUID) (teams.Team, error)
}

// Service owns changes to repository assignments.
type Service struct {
	store Assignments
	teams Teams
	tx    Transactions
}

// NewService uses the caller-owned repository and team stores.
func NewService(store Assignments, teamStore Teams, tx Transactions) *Service {
	return &Service{store: store, teams: teamStore, tx: tx}
}

// List returns the full retained catalogue.
func (s *Service) List(ctx context.Context) ([]Repository, error) { return s.store.List(ctx) }

// Get returns one repository, including its assignment.
func (s *Service) Get(ctx context.Context, id string) (Repository, error) {
	return s.store.Get(ctx, id)
}

// Assign changes the assignment if the expected version still matches.
func (s *Service) Assign(ctx context.Context, id string, assignment Assignment, version int64) error {
	ctx, err := s.tx.Begin(ctx)
	if err != nil {
		return err
	}
	defer s.tx.Rollback(ctx)
	if err := s.teams.Lock(ctx); err != nil {
		return err
	}
	if assignment.TeamID != nil {
		t, err := s.teams.Get(ctx, *assignment.TeamID)
		if err != nil {
			return err
		}
		if t.Archived {
			return apperr.ErrConflict
		}
	}
	if err := s.store.Assign(ctx, id, assignment, version); err != nil {
		return err
	}
	return s.tx.Commit(ctx)
}
