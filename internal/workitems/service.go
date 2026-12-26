package workitems

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/jobs"
)

// Client creates the coordinating conversation with a stable request ID.
type Client interface {
	CreateSession(context.Context, config.AgentRef, string) (Allocation, error)
}

// Dependencies supplies caller-owned dependencies for work item coordination.
type Dependencies struct {
	Transactions  Transactions
	Queue         jobs.Scheduler
	Actors        Actors
	Sandboxes     Sandboxes
	Configuration Configuration
	Client        Client
	Opening       OpeningSender
	Locks         jobs.Locker
	Repository    Repository
}

// Service owns work-item creation, assignment and closure.
type Service struct{ deps Dependencies }

// NewService wires work item coordination using the supplied dependencies.
func NewService(deps Dependencies) *Service { return &Service{deps: deps} }

// ErrCreationConflict indicates reuse of a request ID with different creation fields.
var ErrCreationConflict = errors.New("work item creation conflict")

// CreateWorkItem saves a repository work item and queues Foreman startup.
// The caller's request ID can recover an uncertain result.
func (s *Service) CreateWorkItem(ctx context.Context, r CreateRequest) (ID, error) {
	if err := ValidateCreation(r.Creation); err != nil {
		return "", err
	}
	actor, ok := actors.FromContext(ctx)
	if !ok || !r.RequestID.Valid() || strings.TrimSpace(actor.ID) == "" || strings.TrimSpace(actor.Name) == "" {
		return "", apperr.ErrInvalid
	}
	reserved, err := s.reserve(ctx, r, actor)
	if err != nil {
		return "", err
	}
	if reserved.Title != r.Title || reserved.Description != r.Description || reserved.Repository.ID != r.Repository {
		return "", ErrCreationConflict
	}
	return reserved.ID, nil
}

// reserve saves the work item, team and sandbox template together.
// Concurrent retries recover the first successful reservation.
func (s *Service) reserve(ctx context.Context, request CreateRequest, actor actors.Actor) (WorkItem, error) {
	txCtx, err := s.deps.Transactions.Begin(ctx)
	if err != nil {
		return WorkItem{}, err
	}
	defer s.deps.Transactions.Rollback(txCtx)
	// Acquire the configuration lock before resolving a repository. Check a
	// reservation first so retries survive assignment and catalogue changes.
	reserved, err := s.deps.Repository.GetByRequest(txCtx, actor.Issuer, actor.ID, request.RequestID)
	if err == nil {
		return reserved, nil
	}
	if !errors.Is(err, apperr.ErrNotFound) {
		return WorkItem{}, err
	}
	selection, err := s.deps.Configuration.Resolve(txCtx, request.Repository)
	if err != nil {
		reserved, retryErr := s.deps.Repository.GetByRequest(txCtx, actor.Issuer, actor.ID, request.RequestID)
		if retryErr == nil {
			return reserved, nil
		}
		return WorkItem{}, err
	}
	team := selection.Team
	reason := ReasonForemanStartupPending
	w := WorkItem{
		ID: NewID(), Team: selection.TeamID, Title: request.Title, Description: request.Description,
		Repository: selection.Repository, Status: StatusPending, StatusReason: &reason,
	}
	creator, err := s.deps.Actors.GetOrCreate(txCtx, actor)
	if err != nil {
		return WorkItem{}, err
	}
	inserted, err := s.deps.Repository.Create(txCtx, creator, request.RequestID, w, team.Name)
	if err != nil {
		return WorkItem{}, err
	}
	if !inserted {
		return s.deps.Repository.GetByRequest(txCtx, actor.Issuer, actor.ID, request.RequestID)
	}
	if err := s.deps.Repository.Assign(txCtx, w.ID, team); err != nil {
		return WorkItem{}, err
	}
	if err := s.deps.Sandboxes.Reserve(txCtx, w.ID, selection.SandboxTemplate); err != nil {
		return WorkItem{}, err
	}
	if err := s.deps.Queue.Insert(txCtx, jobs.StartForeman{ItemID: string(w.ID)}); err != nil {
		return WorkItem{}, err
	}
	if err := s.deps.Transactions.Commit(txCtx); err != nil {
		return WorkItem{}, err
	}
	w.Foreman = Session{ExpertID: team.Foreman.ID, AgentID: team.Foreman.AgentID}
	return w, nil
}

// BindExpert binds an assigned delegate under the dispatcher's item lock.
func (s *Service) BindExpert(ctx context.Context, id ID, session Allocation, expert string) error {
	target, err := s.deps.Repository.GetExpert(ctx, id, expert)
	if err != nil {
		return err
	}
	return s.bind(ctx, id, target, session)
}

func (s *Service) bind(ctx context.Context, id ID, target Session, session Allocation) error {
	bound := target.SessionID != ""
	if err := target.Bind(session); err != nil {
		return err
	}
	if bound {
		return nil
	}
	return s.deps.Repository.UpdateSession(ctx, id, target)
}

// CompleteWorkItem closes the item on behalf of its assigned foreman.
func (s *Service) CompleteWorkItem(ctx context.Context, id ID, r CompleteRequest) error {
	if err := ValidateSummary(r.Summary); err != nil {
		return err
	}
	return s.close(ctx, id, StatusCompleted, r.Summary, foremanClosure)
}

// CompleteFromWorkspace records completion and schedules sandbox cleanup for a Workspace user.
func (s *Service) CompleteFromWorkspace(ctx context.Context, id ID, summary string) error {
	return s.closeFromWorkspace(ctx, id, StatusCompleted, summary)
}

// CancelWorkItem closes admission and schedules conversation and sandbox cleanup for a Workspace user.
func (s *Service) CancelWorkItem(ctx context.Context, id ID, summary string) error {
	return s.closeFromWorkspace(ctx, id, StatusCanceled, summary)
}

type closureSource uint8

const (
	foremanClosure closureSource = iota
	workspaceClosure
)

func (s *Service) closeFromWorkspace(ctx context.Context, id ID, status Status, summary string) error {
	actor, ok := actors.FromContext(ctx)
	if !ok || actor.ID == "" || actor.Name == "" || actor.Agent != nil {
		return apperr.ErrInvalid
	}
	if len(summary) > summaryLimit {
		return fmt.Errorf("closure text must be at most %d bytes: %w", summaryLimit, apperr.ErrInvalid)
	}
	if strings.TrimSpace(summary) == "" {
		summary = ""
	}
	return s.close(ctx, id, status, summary, workspaceClosure)
}

// close records the actor, outcome and cleanup jobs in the same transaction.
func (s *Service) close(ctx context.Context, id ID, status Status, summary string, source closureSource) error {
	ctx, _, err := s.deps.Transactions.BeginWorkItem(ctx, id)
	if err != nil {
		return err
	}
	defer s.deps.Transactions.Rollback(ctx)
	item, err := s.deps.Repository.GetReservation(ctx, id)
	if err != nil {
		return err
	}
	if source == foremanClosure {
		if err := RequireForeman(ctx, item.Foreman); err != nil {
			return err
		}
	}
	if item.Status == StatusCompleted || item.Status == StatusCanceled {
		return validateClosedOutcome(item, status, summary, source)
	}
	event := cancelItem
	if status == StatusCompleted {
		event = complete
		if source == foremanClosure && item.startupPending() {
			if err := item.transition(ctx, startupAccepted); err != nil {
				return err
			}
		}
	}
	if err := item.transition(ctx, event); err != nil {
		if source == foremanClosure && errors.Is(err, apperr.ErrConflict) {
			return apperr.ErrInvalid
		}
		return err
	}
	if err := s.recordClosure(ctx, id, item.Status, summary); err != nil {
		return err
	}
	return s.deps.Transactions.Commit(ctx)
}

func validateClosedOutcome(item WorkItem, status Status, summary string, source closureSource) error {
	if item.Status == status && (item.Summary == summary || source == workspaceClosure && summary == "") {
		return nil
	}
	if source == workspaceClosure {
		return apperr.ErrConflict
	}
	return apperr.ErrInvalid
}

func (s *Service) recordClosure(ctx context.Context, id ID, status Status, summary string) error {
	actor, ok := actors.FromContext(ctx)
	if !ok || actor.ID == "" || actor.Name == "" {
		return apperr.ErrInvalid
	}
	by, err := s.deps.Actors.GetOrCreate(ctx, actor)
	if err != nil {
		return err
	}
	if err := s.deps.Repository.UpdateStatus(ctx, id, status, summary, by); err != nil {
		return err
	}
	if status == StatusCanceled {
		if err := s.deps.Queue.Insert(ctx, jobs.CancelConversations{ItemID: string(id)}); err != nil {
			return err
		}
	}
	return s.deps.Sandboxes.RequestCleanup(ctx, id)
}
