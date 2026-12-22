package workitems

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/repositories"
	"github.com/ember-workbench/briquettes/internal/teams"
)

// SandboxTemplateBinding retains the selected template identity and deployed name.
type SandboxTemplateBinding struct {
	ID   uuid.UUID
	Name string
}

// Selection freezes the repository, team and sandbox template for new work.
type Selection struct {
	Repository      RepositoryBinding
	TeamID          string
	Team            TeamAssignment
	SandboxTemplate SandboxTemplateBinding
}

// Configuration reads a complete selection in the reservation transaction.
type Configuration interface {
	Resolve(context.Context, string) (Selection, error)
}

// RepositoryCatalogue reads one discovered repository.
type RepositoryCatalogue interface {
	Get(context.Context, string) (repositories.Repository, error)
}

// TeamCatalogue reads an assigned team and its validation feedback.
type TeamCatalogue interface {
	Get(context.Context, uuid.UUID) (teams.Detail, error)
}

// ConfigurationLock serializes assignment changes with new reservations.
type ConfigurationLock interface {
	Lock(context.Context) error
}

// Resolver validates the current repository and team and freezes their values.
type Resolver struct {
	repositories RepositoryCatalogue
	teams        TeamCatalogue
	lock         ConfigurationLock
}

// NewResolver uses the caller-owned catalogues.
func NewResolver(repositories RepositoryCatalogue, teams TeamCatalogue, lock ConfigurationLock) *Resolver {
	return &Resolver{repositories: repositories, teams: teams, lock: lock}
}

// SelectionError explains why the chosen repository cannot receive new work.
type SelectionError struct{ Message string }

func (e *SelectionError) Error() string { return e.Message }
func (e *SelectionError) Unwrap() error { return apperr.ErrInvalid }

// Resolve is called within the reservation transaction.
func (r *Resolver) Resolve(ctx context.Context, id string) (Selection, error) {
	if err := r.lock.Lock(ctx); err != nil {
		return Selection{}, err
	}
	repo, err := r.repositories.Get(ctx, id)
	if errors.Is(err, apperr.ErrNotFound) {
		return Selection{}, &SelectionError{"Repository not found."}
	}
	if err != nil {
		return Selection{}, err
	}
	if !repo.Available || repo.Archived {
		return Selection{}, &SelectionError{"The repository is unavailable or archived."}
	}
	if repo.TeamID == nil {
		return Selection{}, &SelectionError{"Assign an Agent team to the repository before creating work items."}
	}
	team, err := r.teams.Get(ctx, *repo.TeamID)
	if err != nil {
		return Selection{}, err
	}
	if !team.Eligible() {
		return Selection{}, &SelectionError{"The assigned Agent team is archived or has configuration errors."}
	}
	if repo.SandboxTemplateID == nil {
		return Selection{}, &SelectionError{"Assign a sandbox template to the repository before creating work items."}
	}
	if repo.SandboxTemplateArchived {
		return Selection{}, &SelectionError{"The assigned sandbox template is archived. Select a new template."}
	}
	return Selection{Repository: RepositoryBinding{ID: repo.ID, Name: repo.Name, URL: repo.URL, BaseBranch: repo.DefaultBranch}, TeamID: team.ID.String(), Team: freezeTeam(team), SandboxTemplate: SandboxTemplateBinding{ID: *repo.SandboxTemplateID, Name: repo.SandboxTemplateName}}, nil
}

func freezeTeam(team teams.Detail) TeamAssignment {
	assignment := TeamAssignment{Name: team.Name}
	for _, member := range team.Members {
		expert := ExpertAssignment{ID: member.Name, Description: member.Description, AgentID: member.ID}
		if member.ID == team.Foreman {
			assignment.Foreman = expert
		} else {
			assignment.Experts = append(assignment.Experts, expert)
		}
	}
	return assignment
}
