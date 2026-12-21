// Package teams owns reusable Agent team configuration.
package teams

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/ember-workbench/briquettes/internal/agents"
	"github.com/ember-workbench/briquettes/internal/apperr"
)

// Team identifies a stored configuration and its version.
type Team struct {
	ID                uuid.UUID
	Name, Description string
	Foreman           agents.ID
	Experts           []agents.ID
	Archived          bool
	Version           int64
}

// Members returns the Foreman followed by the other Experts.
func (t Team) Members() []agents.ID {
	return append([]agents.ID{t.Foreman}, t.Experts...)
}

// Feedback distinguishes errors that prevent creation from warnings.
type Feedback struct {
	Error   bool
	Message string
}

// Detail includes the current Agent catalogue and validation feedback.
type Detail struct {
	Team
	Members         []agents.Summary
	Feedback        []Feedback
	RepositoryCount int
}

// Eligible reports whether the team can receive new work items.
func (t Detail) Eligible() bool {
	return !t.Archived && !slices.ContainsFunc(t.Feedback, func(f Feedback) bool { return f.Error })
}

// Catalogue reads the deployed Agent configuration by stable ID.
type Catalogue interface {
	GetAgent(context.Context, string, agents.ID) (agents.Profile, error)
}

// Repository persists configuration and counts referencing repositories.
type Repository interface {
	Lock(context.Context) error
	Get(context.Context, uuid.UUID) (Team, error)
	List(context.Context) ([]Team, error)
	Create(context.Context, Team) error
	Update(context.Context, Team) error
	RepositoryCount(context.Context, uuid.UUID) (int, error)
}

// Transactions supplies the command transaction scope.
type Transactions interface {
	Begin(context.Context) (context.Context, error)
	Commit(context.Context) error
	Rollback(context.Context)
}

// Service owns team changes and validation.
type Service struct {
	repo      Repository
	catalogue Catalogue
	tx        Transactions
	namespace string
}

// New wires the team service to catalogue and storage.
func New(repo Repository, catalogue Catalogue, tx Transactions, namespace string) *Service {
	return &Service{repo: repo, catalogue: catalogue, tx: tx, namespace: namespace}
}

// Create saves a new team with an active Foreman.
func (s *Service) Create(ctx context.Context, team Team) (uuid.UUID, error) {
	team.ID = uuid.New()
	team.Version = 1
	team.Archived = false
	if err := s.change(ctx, team, true); err != nil {
		return uuid.Nil, err
	}
	return team.ID, nil
}

// Update saves one complete configuration at its expected version.
func (s *Service) Update(ctx context.Context, team Team) error {
	return s.change(ctx, team, false)
}

func (s *Service) change(ctx context.Context, team Team, create bool) error {
	team.Name = strings.TrimSpace(team.Name)
	if team.Name == "" || team.Foreman == (agents.ID{}) {
		return apperr.ErrInvalid
	}
	if team.Experts == nil {
		team.Experts = []agents.ID{}
	}
	seen := map[agents.ID]bool{}
	for _, id := range team.Members() {
		if id == (agents.ID{}) || seen[id] {
			return apperr.ErrInvalid
		}
		seen[id] = true
	}
	ctx, err := s.tx.Begin(ctx)
	if err != nil {
		return err
	}
	defer s.tx.Rollback(ctx)
	if err := s.repo.Lock(ctx); err != nil {
		return err
	}
	var prior Team
	if !create {
		prior, err = s.repo.Get(ctx, team.ID)
		if err != nil {
			return err
		}
		if prior.Version != team.Version {
			return apperr.ErrConflict
		}
		if (team.Archived || prior.Archived) && (team.Name != prior.Name || team.Description != prior.Description || team.Foreman != prior.Foreman || !slices.Equal(team.Experts, prior.Experts)) {
			return apperr.ErrConflict
		}
		if team.Archived && !prior.Archived {
			count, err := s.repo.RepositoryCount(ctx, team.ID)
			if err != nil {
				return err
			}
			if count != 0 {
				return apperr.ErrConflict
			}
		}
	}
	for _, id := range team.Members() {
		if !create && slices.Contains(prior.Members(), id) && (id != team.Foreman || id == prior.Foreman) {
			continue
		}
		profile, err := s.catalogue.GetAgent(ctx, s.namespace, id)
		if errors.Is(err, apperr.ErrNotFound) || err == nil && profile.Summary.Archived {
			return apperr.ErrInvalid
		}
		if err != nil {
			return err
		}
	}
	if create {
		err = s.repo.Create(ctx, team)
	} else {
		err = s.repo.Update(ctx, team)
	}
	if err != nil {
		return err
	}
	return s.tx.Commit(ctx)
}

// Get reads the current team and its Agent summaries.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Detail, error) {
	t, err := s.repo.Get(ctx, id)
	if err != nil {
		return Detail{}, err
	}
	return s.detail(ctx, t)
}

// List reads teams, including archived teams.
func (s *Service) List(ctx context.Context) ([]Detail, error) {
	items, err := s.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]Detail, 0, len(items))
	for _, team := range items {
		d, err := s.detail(ctx, team)
		if err != nil {
			return nil, err
		}
		result = append(result, d)
	}
	return result, nil
}

func (s *Service) detail(ctx context.Context, t Team) (Detail, error) {
	d := Detail{Team: t, Members: []agents.Summary{}, Feedback: []Feedback{}}
	profiles := []agents.Profile{}
	for _, id := range t.Members() {
		p, err := s.catalogue.GetAgent(ctx, s.namespace, id)
		if err != nil {
			return Detail{}, err
		}
		d.Members = append(d.Members, p.Summary)
		profiles = append(profiles, p)
	}
	d.Feedback = Validate(profiles)
	count, err := s.repo.RepositoryCount(ctx, t.ID)
	d.RepositoryCount = count
	return d, err
}
