package main

import (
	"context"

	"github.com/google/uuid"

	"github.com/ember-workbench/briquettes/internal/agents"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/conversations"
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

func (fixtureWorkItems) GetWorkItem(ctx context.Context, id workitems.ID) (workitems.Detail, error) {
	items, _ := (fixtureWorkItems{}).FindWorkItems(ctx)
	if string(id) != items[0].ID {
		return workitems.Detail{}, apperr.ErrNotFound
	}
	item := items[0]
	item.Foreman = workitems.ForemanView{ExpertID: "lead", SessionID: "owner-1"}
	return item, nil
}

type fixtureConversations struct{ server.Conversations }

func (fixtureConversations) Get(_ context.Context, id conversations.ContextID, token string, item workitems.ID) (conversations.Detail, error) {
	if id != "owner-1" || item != "work-1" || token != "" {
		return conversations.Detail{}, apperr.ErrNotFound
	}
	turn := fixtureTurn(string(id), "recent-turn", "The server includes the conversation transcript.")
	turn.Entries = append([]conversations.Entry{{
		ID: "markdown", Kind: conversations.EntryMessage, Role: conversations.SpeakerAgent,
		Text: "[Reference](https://example.com/reference) [Unsafe link](javascript:void(0))",
	}}, turn.Entries...)
	return conversations.Detail{
		ID: string(id), Name: "Worker recovery", ExpertID: "lead", WorkItemID: string(item), IsForeman: true,
		NextPageToken: "older-page",
		Tasks:         []conversations.TaskView{turn},
	}, nil
}

func (fixtureConversations) GetTaskView(_ context.Context, id conversations.ContextID, task string, item workitems.ID) (conversations.TaskView, error) {
	if id != "owner-1" || task != "older-turn" || item != "work-1" {
		return conversations.TaskView{}, apperr.ErrNotFound
	}
	return fixtureTurn(string(id), task, "The server includes the selected older turn."), nil
}

func fixtureTurn(contextID, id, text string) conversations.TaskView {
	return conversations.TaskView{
		ID: id, ContextID: contextID, Status: conversations.StatusCompleted,
		Entries: []conversations.Entry{{ID: id + "-agent", Kind: conversations.EntryMessage, Role: conversations.SpeakerAgent, Text: text}},
	}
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
	delivery := teams.Team{ID: teamID, Name: "Delivery", Description: "Delivery team configuration", Foreman: agentID, Version: 1}
	return []teams.Detail{{Team: delivery}}, nil
}

func (f fixtureTeams) Get(ctx context.Context, id uuid.UUID) (teams.Detail, error) {
	if id != teamID {
		return teams.Detail{}, apperr.ErrNotFound
	}
	items, _ := f.List(ctx)
	return items[0], nil
}

type fixtureAgents struct{ server.AgentProfiles }

func (fixtureAgents) ListAgents(context.Context, string, bool) ([]agents.Summary, error) {
	return []agents.Summary{{ID: agentID, Name: "Atlas Research", Readiness: agents.Ready}}, nil
}

func (fixtureAgents) GetAgent(_ context.Context, _ string, id agents.ID) (agents.Profile, error) {
	if id != agentID {
		return agents.Profile{}, apperr.ErrNotFound
	}
	return agents.Profile{
		Summary: agents.Summary{ID: id, Name: "Atlas Research", Readiness: agents.Ready},
	}, nil
}

func (fixtureAgents) ListSandboxTemplates(context.Context, string) ([]agents.SandboxTemplateSummary, error) {
	return []agents.SandboxTemplateSummary{{ID: templateID, Name: "development", Readiness: agents.Ready}}, nil
}
