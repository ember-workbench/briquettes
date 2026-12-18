package workitems

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/apperr"
)

func TestCreationAndCompletionValidation(t *testing.T) {
	require.NoError(t, ValidateCreation(Creation{Title: "Title", Description: "Details", Repository: "demo"}))
	for _, r := range []Creation{{}, {Title: " ", Description: "Details", Repository: "demo"}, {Title: "Title", Description: "Details", Repository: "bad/name"}, {Title: strings.Repeat("x", 16385), Description: "Details", Repository: "demo"}} {
		require.ErrorIs(t, ValidateCreation(r), apperr.ErrInvalid)
	}
	for _, s := range []string{"", " ", strings.Repeat("x", 16385)} {
		require.ErrorIs(t, ValidateSummary(s), apperr.ErrInvalid)
	}
	require.NoError(t, ValidateSummary("Done"))
}

func TestMembershipChecksBothConversationAndPinnedAgent(t *testing.T) {
	t.Parallel()
	foreman := Session{ExpertID: "lead", SessionID: "owner"}
	bindings := map[string]Session{"owner": foreman, "expert": {ExpertID: "foreman", SessionID: "expert"}}
	for _, tc := range []struct {
		name, session, agent string
		member, owner        bool
	}{
		{"foreman", "owner", "lead", true, true},
		{"expert", "expert", "foreman", true, false},
		{"wrong session", "expert", "lead", false, false},
		{"unassigned", "other", "foreman", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			actor := actors.Actor{ID: "actor", Name: "Caller", Agent: &actors.AgentSession{SessionID: tc.session, Name: tc.agent}}
			ctx := actors.WithActor(t.Context(), actor)
			require.Equal(t, tc.member, (ConversationBinding{Session: bindings[tc.session], WorkItemID: "item"}).RequireMember(ctx, "item") == nil)
			err := RequireForeman(ctx, foreman)
			require.Equal(t, tc.owner, err == nil)
		})
	}
	ctx := actors.WithActor(t.Context(), actors.Actor{ID: "person", Name: "Taylor"})
	require.NoError(t, (ConversationBinding{Session: foreman, WorkItemID: "item"}).RequireMember(ctx, "item"))
	err := RequireForeman(ctx, foreman)
	require.ErrorIs(t, err, apperr.ErrInvalid)
}

func TestSessionCannotBeReassigned(t *testing.T) {
	session := Session{ExpertID: "spec"}
	require.ErrorIs(t, session.Bind("invalid/path"), apperr.ErrUnavailable)
	require.NoError(t, session.Bind("original"))
	require.NoError(t, session.Bind("original"))
	require.ErrorIs(t, session.Bind("other"), apperr.ErrInvalid)
	require.Equal(t, "original", session.SessionID)
}
