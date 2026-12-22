// Package agents maintains Briquettes's namespace-scoped catalogue of deployed Agents.
package agents

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/ember-workbench/briquettes/internal/apperr"
)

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
	if a != nil && !a.valid() {
		return fmt.Errorf("invalid Agent %q: %w", name, apperr.ErrInvalid)
	}
	return s.apply(ctx, name, func(tx context.Context) error { return s.repository.SaveAgent(tx, s.namespace, name, a) })
}

// ApplySandboxTemplate records readiness or archives a confirmed missing template.
func (s *Service) ApplySandboxTemplate(ctx context.Context, name string, t *SandboxTemplate) error {
	if t != nil && (t.ID == uuid.Nil || (t.Readiness != Ready && t.Readiness != Pending && t.Readiness != Failed && t.Readiness != Unknown)) {
		return fmt.Errorf("invalid SandboxTemplate %q: %w", name, apperr.ErrInvalid)
	}
	return s.apply(ctx, name, func(tx context.Context) error { return s.repository.SaveSandboxTemplate(tx, s.namespace, name, t) })
}

// ApplyHarness updates the runtime and matching live Agent links together.
// A nil observation archives the current Harness.
func (s *Service) ApplyHarness(ctx context.Context, name string, h *Harness) error {
	if h != nil && !h.valid() {
		return fmt.Errorf("invalid Harness %q: %w", name, apperr.ErrInvalid)
	}
	return s.apply(ctx, name, func(tx context.Context) error { return s.repository.SaveHarness(tx, s.namespace, name, h) })
}

// ApplyTemplate updates shared capabilities and links, or archives a missing template.
func (s *Service) ApplyTemplate(ctx context.Context, name string, t *AgentTemplate) error {
	if t != nil && !t.valid() {
		return fmt.Errorf("invalid AgentTemplate %q: %w", name, apperr.ErrInvalid)
	}
	return s.apply(ctx, name, func(tx context.Context) error { return s.repository.SaveTemplate(tx, s.namespace, name, t) })
}

// ApplyModel reconciles model metadata and its active references atomically.
// A nil model archives the previous occupant.
func (s *Service) ApplyModel(ctx context.Context, name string, m *ModelConfig) error {
	if m != nil && (m.ID == uuid.Nil || m.Provider == "") {
		return fmt.Errorf("invalid ModelConfig %q: %w", name, apperr.ErrInvalid)
	}
	return s.apply(ctx, name, func(tx context.Context) error { return s.repository.SaveModel(tx, s.namespace, name, m) })
}

// ApplyPolicy updates explicit grants, or archives a missing policy.
// Readiness and policy application remain independent Agent observations.
func (s *Service) ApplyPolicy(ctx context.Context, name string, p *EgressPolicy) error {
	if p != nil {
		if err := p.validate(); err != nil {
			return fmt.Errorf("invalid EgressPolicy %q: %w: %w", name, apperr.ErrInvalid, err)
		}
	}
	return s.apply(ctx, name, func(tx context.Context) error { return s.repository.SavePolicy(tx, s.namespace, name, p) })
}

// ApplyLibrary commits the current text, key lifecycle and dependent links together.
// A nil library archives it and retains its last known contents.
func (s *Service) ApplyLibrary(ctx context.Context, name string, l *PromptLibrary) error {
	if l != nil {
		if _, invalid := l.Entries[""]; invalid {
			return fmt.Errorf("invalid prompt key in %q: %w", name, apperr.ErrInvalid)
		}
	}
	return s.apply(ctx, name, func(tx context.Context) error { return s.repository.SaveLibrary(tx, s.namespace, name, l) })
}

// ApplyDiscovery commits one complete authorized inventory. An empty list
// archives the namespace's previous advertisements without changing selections.
func (s *Service) ApplyDiscovery(ctx context.Context, servers []MCPServer) error {
	for _, server := range servers {
		if !server.valid() {
			return fmt.Errorf("missing MCP discovery identity: %w", apperr.ErrInvalid)
		}
	}
	return s.apply(ctx, s.namespace, func(tx context.Context) error { return s.repository.SaveDiscovery(tx, s.namespace, servers) })
}

func (s *Service) apply(ctx context.Context, name string, write func(context.Context) error) error {
	if s.namespace == "" || name == "" {
		return fmt.Errorf("missing catalogue namespace or name: %w", apperr.ErrInvalid)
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
