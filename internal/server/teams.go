package server

import (
	"context"
	"strconv"

	"github.com/google/uuid"

	"github.com/ember-workbench/briquettes/internal/agents"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/teams"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

func etag(version int64) string { return strconv.Quote(strconv.FormatInt(version, 10)) }

func expectedVersion(tag string) (int64, error) {
	value, err := strconv.Unquote(tag)
	if err != nil {
		return 0, apperr.ErrInvalid
	}
	version, err := strconv.ParseInt(value, 10, 64)
	if err != nil || version <= 0 {
		return 0, apperr.ErrInvalid
	}
	return version, nil
}

func teamResponse(t teams.Detail) briquettesapi.Team {
	result := briquettesapi.Team{
		ID: t.ID, Name: t.Name, Description: t.Description, ForemanID: uuid.UUID(t.Foreman),
		ExpertIds: make([]uuid.UUID, len(t.Experts)), Archived: t.Archived, Version: t.Version,
		Members: make([]briquettesapi.AgentSummary, len(t.Members)), RepositoryCount: t.RepositoryCount,
		Feedback: make([]struct {
			Error   bool   `json:"error"`
			Message string `json:"message"`
		}, len(t.Feedback)),
	}
	for i, id := range t.Experts {
		result.ExpertIds[i] = uuid.UUID(id)
	}
	for i, member := range t.Members {
		result.Members[i] = agentSummary(member)
	}
	for i, feedback := range t.Feedback {
		result.Feedback[i].Error = feedback.Error
		result.Feedback[i].Message = feedback.Message
	}
	return result
}

// ListTeams returns all teams including archived teams.
func (h *handlers) ListTeams(ctx context.Context, _ briquettesapi.ListTeamsRequestObject) (briquettesapi.ListTeamsResponseObject, error) {
	if h.options.Teams == nil {
		return nil, apperr.ErrUnavailable
	}
	items, err := h.options.Teams.List(ctx)
	if err != nil {
		return nil, err
	}
	result := briquettesapi.ListTeams200JSONResponse{Teams: make([]briquettesapi.Team, len(items))}
	for i, t := range items {
		result.Teams[i] = teamResponse(t)
	}
	return result, nil
}

// GetTeam reads one team and its current configuration version.
func (h *handlers) GetTeam(ctx context.Context, r briquettesapi.GetTeamRequestObject) (briquettesapi.GetTeamResponseObject, error) {
	if h.options.Teams == nil {
		return nil, apperr.ErrUnavailable
	}
	item, err := h.options.Teams.Get(ctx, r.ID)
	if err != nil {
		return nil, err
	}
	return briquettesapi.GetTeam200JSONResponse{Body: teamResponse(item), Headers: briquettesapi.GetTeam200ResponseHeaders{ETag: etag(item.Version)}}, nil
}

// CreateTeam saves a new team with its selected Foreman.
func (h *handlers) CreateTeam(ctx context.Context, r briquettesapi.CreateTeamRequestObject) (briquettesapi.CreateTeamResponseObject, error) {
	if h.options.Teams == nil {
		return nil, apperr.ErrUnavailable
	}
	if r.Body == nil {
		return nil, apperr.ErrInvalid
	}
	t := teams.Team{Name: r.Body.Name, Foreman: agents.ID(r.Body.ForemanID)}
	if r.Body.Description != nil {
		t.Description = *r.Body.Description
	}
	id, err := h.options.Teams.Create(ctx, t)
	if err != nil {
		return nil, err
	}
	item, err := h.options.Teams.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return briquettesapi.CreateTeam201JSONResponse{Body: teamResponse(item), Headers: briquettesapi.CreateTeam201ResponseHeaders{ETag: etag(item.Version), Location: "/api/teams/" + id.String()}}, nil
}

// UpdateTeam applies a complete team configuration at its expected version.
func (h *handlers) UpdateTeam(ctx context.Context, r briquettesapi.UpdateTeamRequestObject) (briquettesapi.UpdateTeamResponseObject, error) {
	if h.options.Teams == nil {
		return nil, apperr.ErrUnavailable
	}
	version, err := expectedVersion(r.Params.IfMatch)
	if err != nil || r.Body == nil {
		return nil, apperr.ErrInvalid
	}
	t := teams.Team{ID: r.ID, Name: r.Body.Name, Description: r.Body.Description, Foreman: agents.ID(r.Body.ForemanID), Archived: r.Body.Archived, Version: version, Experts: make([]agents.ID, len(r.Body.ExpertIds))}
	for i, id := range r.Body.ExpertIds {
		t.Experts[i] = agents.ID(id)
	}
	if err := h.options.Teams.Update(ctx, t); err != nil {
		return nil, err
	}
	item, err := h.options.Teams.Get(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	return briquettesapi.UpdateTeam200JSONResponse{Body: teamResponse(item), Headers: briquettesapi.UpdateTeam200ResponseHeaders{ETag: etag(item.Version)}}, nil
}
