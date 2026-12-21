package workitems

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/agents"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/teams"
)

func TestSessionMatchesRequiresCompleteIdentity(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		session *Session
		agent   *actors.AgentSession
	}{
		{name: "nil assignment", agent: &actors.AgentSession{Name: "lead", SessionID: "session"}},
		{name: "nil caller", session: &Session{ExpertID: "lead", SessionID: "session"}},
		{name: "empty names", session: &Session{SessionID: "session"}, agent: &actors.AgentSession{SessionID: "session"}},
		{name: "empty sessions", session: &Session{ExpertID: "lead"}, agent: &actors.AgentSession{Name: "lead"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.False(t, tc.session.Matches(tc.agent))
		})
	}
}

func TestFreezeTeamRetainsRosterAndGuidance(t *testing.T) {
	t.Parallel()
	team := teams.Detail{Team: teams.Team{Name: "Delivery", Foreman: agents.ID{1}}, Members: []agents.Summary{{ID: agents.ID{1}, Name: "lead"}, {ID: agents.ID{2}, Name: "review", Description: "Review changes."}, {ID: agents.ID{3}, Name: "spec", Description: "Clarify requirements."}}}
	frozen := freezeTeam(team)
	team.Name = "Replacement"
	team.Members[1].Description = "Changed"
	require.Equal(t, "Delivery", frozen.Name)
	require.Equal(t, "lead", frozen.Foreman.ID)
	require.ElementsMatch(t, []ExpertAssignment{
		{ID: "review", Description: "Review changes.", AgentID: agents.ID{2}},
		{ID: "spec", Description: "Clarify requirements.", AgentID: agents.ID{3}},
	}, frozen.Experts)
}

func TestMemberRequiresItemScopeForUsersAndAgents(t *testing.T) {
	t.Parallel()
	binding := ConversationBinding{WorkItemID: "item", Session: Session{ExpertID: "spec", SessionID: "session"}}
	for _, tc := range []struct {
		name  string
		actor actors.Actor
	}{
		{name: "shared workspace user", actor: actors.Actor{ID: "another-user", Name: "Taylor"}},
		{name: "assigned expert", actor: actors.Actor{
			ID: "agent", Name: "spec", Agent: &actors.AgentSession{Name: "spec", SessionID: "session"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := actors.WithActor(t.Context(), tc.actor)
			require.NoError(t, binding.RequireMember(ctx, "item"))
			require.ErrorIs(t, binding.RequireMember(ctx, "other-item"), apperr.ErrInvalid)
		})
	}
}
