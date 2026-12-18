package workitems

import (
	"context"
	"fmt"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/config"
)

// Session identifies one expert's conversation on a work item.
type Session struct {
	ExpertID  string
	SessionID string
}

// Matches verifies the authenticated agent and its assigned conversation together.
func (s *Session) Matches(agent *actors.AgentSession) bool {
	return s != nil && agent != nil && agent.Name != "" && agent.Name == s.ExpertID &&
		agent.SessionID != "" && agent.SessionID == s.SessionID
}

// RequireForeman checks the caller against the saved coordinating session.
func RequireForeman(ctx context.Context, foreman Session) error {
	actor, ok := actors.FromContext(ctx)
	if !ok || actor.ID == "" || actor.Name == "" || !foreman.Matches(actor.Agent) {
		return apperr.ErrInvalid
	}
	return nil
}

// TeamAssignment freezes the configured roster before any session is allocated.
type TeamAssignment struct {
	Name, Foreman string
	Experts       []ExpertAssignment
}

// ExpertAssignment retains an expert's name and guidance for the foreman.
type ExpertAssignment struct{ ID, Description string }

func freezeTeam(team config.Team) TeamAssignment {
	a := TeamAssignment{Name: team.Name, Foreman: team.Foreman}
	for id, expert := range team.Experts {
		a.Experts = append(a.Experts, ExpertAssignment{ID: id, Description: expert.Description})
	}
	return a
}

// Bind accepts retries of the first conversation and refuses reassignment.
func (s *Session) Bind(session string) error {
	if !ValidSessionID(session) {
		return fmt.Errorf("invalid session: %w", apperr.ErrUnavailable)
	}
	if s.SessionID != "" && s.SessionID != session {
		return apperr.ErrInvalid
	}
	s.SessionID = session
	return nil
}

// RequireMember checks item scope and both parts of an agent's identity.
func (b ConversationBinding) RequireMember(ctx context.Context, id ID) error {
	actor, ok := actors.FromContext(ctx)
	if b.WorkItemID != id || (ok && actor.Agent != nil && !b.Matches(actor.Agent)) {
		return apperr.ErrInvalid
	}
	return nil
}
