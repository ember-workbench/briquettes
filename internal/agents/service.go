// Package agents maintains Briquettes's namespace-scoped catalogue of deployed Agents.
package agents

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// ID identifies an Agent across observations and archival.
type ID uuid.UUID

// Condition is an independent health signal reported by a resource.
type Condition struct {
	Type, Status, Reason, Message string
	ObservedGeneration            int64
	LastTransitionTime            time.Time
}

// Agent captures deployment identity and preparation status, independently of assignments.
type Agent struct {
	ID                                                       ID
	HarnessName                                              string
	DesiredRevision, LatestSuccessfulRevision, WorkloadImage string
	ObservedGeneration                                       int64
	Conditions                                               []Condition
	Warnings                                                 []string
}

// Harness describes the runtime selected by an Agent.
type Harness struct {
	ID                     uuid.UUID
	Runtime, WorkloadImage string
}

// Kind distinguishes resources that may share a deployed name.
type Kind string

const (
	// AgentKind identifies deployed agents.
	AgentKind Kind = "Agent"
	// HarnessKind identifies agent runtimes.
	HarnessKind Kind = "Harness"
)

// Key addresses the current occupant of a name within one namespace.
type Key struct {
	Kind Kind
	Name string
}

// Repository archives superseded identities and saves the current occupant
// in the caller's transaction. A nil occupant means confirmed absence.
type Repository interface {
	SaveAgent(context.Context, string, string, *Agent) error
	SaveHarness(context.Context, string, string, *Harness) error
}

// Transactions scopes a change and its affected links.
type Transactions interface {
	Begin(context.Context) (context.Context, error)
	Commit(context.Context) error
	Rollback(context.Context)
}

// Service applies observations from one namespace.
type Service struct {
	namespace    string
	repository   Repository
	transactions Transactions
}

// NewService borrows the repository and transaction manager.
func NewService(namespace string, repository Repository, transactions Transactions) *Service {
	return &Service{namespace, repository, transactions}
}

// ApplyAgent records identity independently of Harness availability.
// A nil observation archives the current Agent.
func (s *Service) ApplyAgent(ctx context.Context, name string, a *Agent) error {
	if a != nil && (uuid.UUID(a.ID) == uuid.Nil || a.HarnessName == "") {
		return fmt.Errorf("invalid Agent %q", name)
	}
	return s.apply(ctx, name, func(tx context.Context) error { return s.repository.SaveAgent(tx, s.namespace, name, a) })
}

// ApplyHarness updates the runtime and matching live Agent links together.
// A nil observation archives the current Harness.
func (s *Service) ApplyHarness(ctx context.Context, name string, h *Harness) error {
	if h != nil && (h.ID == uuid.Nil || h.Runtime == "") {
		return fmt.Errorf("invalid Harness %q", name)
	}
	return s.apply(ctx, name, func(tx context.Context) error { return s.repository.SaveHarness(tx, s.namespace, name, h) })
}

func (s *Service) apply(ctx context.Context, name string, write func(context.Context) error) error {
	if s.namespace == "" || name == "" {
		return fmt.Errorf("missing catalogue namespace or name")
	}
	tx, err := s.transactions.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin catalogue change: %w", err)
	}
	defer s.transactions.Rollback(tx)
	if err := write(tx); err != nil {
		return fmt.Errorf("apply catalogue change: %w", err)
	}
	return s.transactions.Commit(tx)
}
