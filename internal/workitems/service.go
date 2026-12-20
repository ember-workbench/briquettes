package workitems

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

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
	Namespace    string
	Catalogue    AgentCatalogue
	Transactions Transactions
	Queue        jobs.Scheduler
	Actors       Actors
	Sandboxes    Sandboxes
	Config       *config.Config
	Client       Client
	Repository   Repository
}

// Service owns work-item creation, assignment and closure.
type Service struct{ deps Dependencies }

// NewService wires work item coordination using the supplied dependencies.
func NewService(deps Dependencies) *Service { return &Service{deps: deps} }

const providerTimeout = 30 * time.Second

// ErrCreationConflict indicates reuse of a request ID with different creation fields.
var ErrCreationConflict = errors.New("work item creation conflict")

// CreateWorkItem allocates a repository work item and waits for its
// Foreman assignment to be recorded. The caller's request ID can recover an uncertain result.
func (s *Service) CreateWorkItem(ctx context.Context, r CreateRequest) (ID, error) {
	if err := ValidateCreation(r.Creation); err != nil {
		return "", err
	}
	actor, ok := actors.FromContext(ctx)
	if !ok || !r.RequestID.Valid() || strings.TrimSpace(actor.ID) == "" || strings.TrimSpace(actor.Name) == "" {
		return "", apperr.ErrInvalid
	}
	item, resolveErr := resolve(s.deps.Config, r.Creation)
	team, ok := s.deps.Config.RepositoryTeam(r.Repository)
	if resolveErr == nil && !ok {
		resolveErr = apperr.ErrInvalid
	}
	var reserved WorkItem
	var err error
	if resolveErr != nil {
		reserved, err = s.deps.Repository.GetByRequest(ctx, actor.Issuer, actor.ID, r.RequestID)
		if errors.Is(err, apperr.ErrNotFound) {
			return "", resolveErr
		}
	} else {
		item.ID = NewID()
		reserved, err = s.reserve(ctx, r.RequestID, actor, item, freezeTeam(team), s.deps.Config.Repositories[r.Repository].Sandbox)
	}
	if err != nil {
		return "", err
	}
	if reserved.Title != r.Title || reserved.Description != r.Description || reserved.Repository.Name != r.Repository {
		return "", ErrCreationConflict
	}
	if reserved.Foreman.SessionID != "" {
		return reserved.ID, nil
	}
	// Allocation uses the same provider request ID after a lost reply or concurrent retry.
	attempt, cancel := context.WithTimeout(ctx, providerTimeout)
	defer cancel()
	session, err := s.deps.Client.CreateSession(attempt, config.AgentRef{Name: reserved.Foreman.ExpertID}, string(reserved.ID))
	if err != nil {
		return "", fmt.Errorf("%w: %w", apperr.ErrUnavailable, err)
	}
	return s.bindForeman(ctx, reserved.ID, session)
}

// reserve saves the work item, team and optional sandbox template together.
// Concurrent retries recover the first successful reservation.
func (s *Service) reserve(ctx context.Context, requestID RequestID, actor actors.Actor, w WorkItem, team TeamAssignment, template string) (WorkItem, error) {
	txCtx, err := s.deps.Transactions.Begin(ctx)
	if err != nil {
		return WorkItem{}, err
	}
	defer s.deps.Transactions.Rollback(txCtx)
	creator, err := s.deps.Actors.GetOrCreate(txCtx, actor)
	if err != nil {
		return WorkItem{}, err
	}
	inserted, err := s.deps.Repository.Create(txCtx, creator, requestID, w, team.Name)
	if err != nil {
		return WorkItem{}, err
	}
	if !inserted {
		return s.deps.Repository.GetByRequest(txCtx, actor.Issuer, actor.ID, requestID)
	}
	ids, err := s.deps.Catalogue.ActiveAgentIDs(txCtx, s.deps.Namespace, team.names())
	if err != nil {
		return WorkItem{}, fmt.Errorf("resolve assigned Agents: %w", err)
	}
	if err := team.bindAgents(ids); err != nil {
		return WorkItem{}, err
	}
	if err := s.deps.Repository.Assign(txCtx, w.ID, team); err != nil {
		return WorkItem{}, err
	}
	if template != "" {
		if err := s.deps.Sandboxes.Reserve(txCtx, w.ID, template); err != nil {
			return WorkItem{}, err
		}
	}
	if err := s.deps.Transactions.Commit(txCtx); err != nil {
		return WorkItem{}, err
	}
	w.Foreman = Session{ExpertID: team.Foreman.ID, AgentID: team.Foreman.AgentID}
	return w, nil
}

// bindForeman checks the frozen identity under the item lock. Concurrent
// attempts must agree on the session and prepared revision.
func (s *Service) bindForeman(ctx context.Context, id ID, session Allocation) (ID, error) {
	ctx, _, err := s.deps.Transactions.BeginWorkItem(ctx, id)
	if err != nil {
		return "", err
	}
	defer s.deps.Transactions.Rollback(ctx)
	item, err := s.deps.Repository.GetReservation(ctx, id)
	if err != nil {
		return "", err
	}
	if err := s.bind(ctx, id, item.Foreman, session); err != nil {
		return "", err
	}
	if err := s.deps.Transactions.Commit(ctx); err != nil {
		return "", err
	}
	return id, nil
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
	return s.close(ctx, id, StatusCompleted, r.Summary)
}

// CancelWorkItem closes admission and schedules conversation and sandbox cleanup.
func (s *Service) CancelWorkItem(ctx context.Context, id ID) error {
	return s.close(ctx, id, StatusCanceled, "")
}

// close records the actor, outcome and cleanup jobs in the same transaction.
func (s *Service) close(ctx context.Context, id ID, status, summary string) error {
	ctx, open, err := s.deps.Transactions.BeginWorkItem(ctx, id)
	if err != nil {
		return err
	}
	defer s.deps.Transactions.Rollback(ctx)
	item, err := s.deps.Repository.GetReservation(ctx, id)
	if err != nil {
		return err
	}
	if err = item.checkClosure(ctx, status, summary); err != nil || !open {
		return err
	}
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
	if err := s.deps.Sandboxes.RequestCleanup(ctx, id); err != nil {
		return err
	}
	return s.deps.Transactions.Commit(ctx)
}

const startingBranch = "main"

// resolve freezes the configured repository binding for a validated request.
// It returns an open work item without an ID; the application service allocates
// that identity. Unknown repositories wrap apperr.ErrInvalid.
func resolve(c *config.Config, s Creation) (WorkItem, error) {
	repo, ok := c.Repositories[s.Repository]
	if !ok {
		return WorkItem{}, fmt.Errorf("unknown repository %q: %w", s.Repository, apperr.ErrInvalid)
	}
	return WorkItem{Team: repo.Team, Title: s.Title, Description: s.Description, Repository: RepositoryBinding{Name: s.Repository, URL: repo.URL, BaseBranch: startingBranch}, Status: StatusOpen}, nil
}
