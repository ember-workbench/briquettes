package main

import (
	"context"

	"github.com/google/uuid"

	"github.com/ember-workbench/briquettes/internal/agents"
	"github.com/ember-workbench/briquettes/internal/repositories"
	"github.com/ember-workbench/briquettes/internal/server"
	"github.com/ember-workbench/briquettes/internal/teams"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

var (
	teamID     = uuid.MustParse("11111111-1111-4111-8111-111111111111")
	templateID = uuid.MustParse("22222222-2222-4222-8222-222222222222")
	agentID    = agents.ID(uuid.MustParse("33333333-3333-4333-8333-333333333333"))
)

type fixtureWorkItems struct {
	server.Commands
	server.Queries
}

func (fixtureWorkItems) FindWorkItems(context.Context) ([]workitems.Detail, error) {
	return []workitems.Detail{{
		ID: "work-1", Title: "Fix worker recovery", Description: "Recover interrupted work without duplicating messages.",
		Status: "open", Repository: workitems.RepositoryView{ID: "briquettes", Name: "briquettes"},
		SandboxTemplate: workitems.SandboxTemplateView{ID: templateID.String(), Name: "development"},
	}}, nil
}

type fixtureRepositories struct{ server.Catalog }

func (fixtureRepositories) List(context.Context) ([]repositories.Repository, error) {
	return []repositories.Repository{{
		ID: "briquettes", Name: "briquettes", URL: "https://github.com/example/briquettes.git", DefaultBranch: "main", Available: true,
		TeamID: &teamID, TeamName: "Delivery", SandboxTemplateID: &templateID, SandboxTemplateName: "development",
		SandboxTemplateReadiness: agents.Ready,
	}}, nil
}

type fixtureTeams struct{ server.Teams }

func (fixtureTeams) List(context.Context) ([]teams.Detail, error) {
	delivery := teams.Team{ID: teamID, Name: "Delivery", Foreman: agentID, Version: 1}
	return []teams.Detail{{Team: delivery}}, nil
}

type fixtureAgents struct{ server.AgentProfiles }

func (fixtureAgents) ListAgents(context.Context, string, bool) ([]agents.Summary, error) {
	return []agents.Summary{{ID: agentID, Name: "Atlas Research", Readiness: agents.Ready}}, nil
}

func (fixtureAgents) ListSandboxTemplates(context.Context, string) ([]agents.SandboxTemplateSummary, error) {
	return []agents.SandboxTemplateSummary{{ID: templateID, Name: "development", Readiness: agents.Ready}}, nil
}
