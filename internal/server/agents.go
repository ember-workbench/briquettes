package server

import (
	"context"

	"github.com/ember-workbench/briquettes/internal/agents"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

// AgentProfiles supplies read-only, namespace-scoped catalogue projections.
type AgentProfiles interface {
	ListAgents(context.Context, string, bool) ([]agents.Summary, error)
	GetAgent(context.Context, string, agents.ID) (agents.Profile, error)
}

// ListAgents serves summaries without contacting a provider.
func (h *handlers) ListAgents(
	ctx context.Context,
	r briquettesapi.ListAgentsRequestObject,
) (briquettesapi.ListAgentsResponseObject, error) {
	if h.options.AgentProfiles == nil {
		return nil, apperr.ErrUnavailable
	}
	includeArchived := r.Params.Archived != nil && *r.Params.Archived
	items, err := h.options.AgentProfiles.ListAgents(ctx, h.options.Namespace, includeArchived)
	if err != nil {
		return nil, err
	}
	result := briquettesapi.ListAgents200JSONResponse{Agents: make([]briquettesapi.AgentSummary, len(items))}
	for i, item := range items {
		result.Agents[i] = agentSummary(item)
	}
	return result, nil
}

// GetAgent serves the retained identity addressed by UUID.
func (h *handlers) GetAgent(
	ctx context.Context,
	r briquettesapi.GetAgentRequestObject,
) (briquettesapi.GetAgentResponseObject, error) {
	if h.options.AgentProfiles == nil {
		return nil, apperr.ErrUnavailable
	}
	p, err := h.options.AgentProfiles.GetAgent(ctx, h.options.Namespace, agents.ID(r.ID))
	if err != nil {
		return nil, err
	}
	return briquettesapi.GetAgent200JSONResponse{
		NetworkPolicies: agentNetworkPolicies(p.NetworkPolicies),
		Skills:          append([]string{}, p.Skills...), ToolServers: agentToolServers(p.ToolServers), Subagents: agentSubagents(p.Subagents),
		Instructions: agentPrompt(p.Instructions), PromptSources: agentPromptSources(p.PromptSources),
		Summary: agentSummary(p.Summary), Notices: agentNotices(p.Notices),
		ConfigurationAvailable: p.ConfigurationAvailable, HarnessAvailable: p.HarnessAvailable,
		ModelAvailable: p.ModelAvailable, PreviousRevisionPrepared: p.PreviousRevisionPrepared,
	}, nil
}

func agentPromptSources(items []agents.PromptDocument) []briquettesapi.AgentPromptSource {
	sources := make([]briquettesapi.AgentPromptSource, len(items))
	for i, source := range items {
		entries := make([]briquettesapi.AgentPromptEntry, len(source.Entries))
		for j, entry := range source.Entries {
			entries[j] = briquettesapi.AgentPromptEntry{Key: entry.Key, Body: entry.Body}
		}
		sources[i] = briquettesapi.AgentPromptSource{
			Name:      source.Name,
			Alias:     source.Alias,
			Available: source.Available,
			Entries:   entries,
		}
	}
	return sources
}

func agentToolServers(items []agents.ToolServer) []briquettesapi.AgentToolServer {
	servers := make([]briquettesapi.AgentToolServer, len(items))
	for i, server := range items {
		tools := make([]briquettesapi.AgentTool, len(server.Tools))
		for j, tool := range server.Tools {
			tools[j] = briquettesapi.AgentTool{Name: tool.Name, Description: tool.Description, Available: tool.Available}
		}
		servers[i] = briquettesapi.AgentToolServer{
			Name:            server.Name,
			Available:       server.Available,
			AllTools:        server.AllTools,
			RequireApproval: server.RequireApproval,
			Tools:           tools,
		}
	}
	return servers
}

func agentSubagents(items []agents.SubagentView) []briquettesapi.AgentSubagent {
	subagents := make([]briquettesapi.AgentSubagent, len(items))
	for i, subagent := range items {
		subagents[i] = briquettesapi.AgentSubagent{
			Alias:     subagent.Alias,
			Target:    subagent.Target,
			Mode:      subagent.Mode,
			Available: subagent.Available,
		}
	}
	return subagents
}

func agentNetworkPolicies(items []agents.NetworkPolicy) []briquettesapi.AgentNetworkPolicy {
	policies := make([]briquettesapi.AgentNetworkPolicy, len(items))
	for i, policy := range items {
		destinations := make([]briquettesapi.AgentDestination, len(policy.Destinations))
		for j, dest := range policy.Destinations {
			destinations[j] = briquettesapi.AgentDestination{Origin: dest.Origin, Headers: append([]string{}, dest.Headers...)}
		}
		policies[i] = briquettesapi.AgentNetworkPolicy{
			Name:         policy.Name,
			Available:    policy.Available,
			Destinations: destinations,
		}
	}
	return policies
}

func agentNotices(items []agents.Notice) []briquettesapi.AgentNotice {
	notices := make([]briquettesapi.AgentNotice, len(items))
	for i, notice := range items {
		notices[i] = briquettesapi.AgentNotice(notice)
	}
	return notices
}

func agentSummary(s agents.Summary) briquettesapi.AgentSummary {
	return briquettesapi.AgentSummary{
		ID: [16]byte(s.ID), Name: s.Name, Description: s.Description, Archived: s.Archived,
		Readiness: briquettesapi.AgentReadiness(s.Readiness),
		Harness:   s.Harness, Provider: s.Provider, Model: s.Model,
	}
}

func agentPrompt(p agents.Prompt) briquettesapi.AgentPrompt {
	return briquettesapi.AgentPrompt{Body: p.Body, Library: p.Library, Key: p.Key, Available: p.Available}
}
