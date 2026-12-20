package workitems

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/agents"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/config"
)

// Allocation identifies the Agent and revision used to open a conversation.
type Allocation struct {
	SessionID        string
	AgentID          agents.ID
	PreparedRevision string
}

// Session identifies one expert's conversation on a work item.
type Session struct {
	AgentID          agents.ID
	ExpertID         string
	SessionID        string
	PreparedRevision string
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
	Name    string
	Foreman ExpertAssignment
	Experts []ExpertAssignment
}

// ExpertAssignment retains an expert's name and guidance for the foreman.
type ExpertAssignment struct {
	ID, Description string
	AgentID         agents.ID
}

func (a TeamAssignment) names() []string {
	names := make([]string, 1, len(a.Experts)+1)
	names[0] = a.Foreman.ID
	for _, e := range a.Experts {
		names = append(names, e.ID)
	}
	return names
}

// MissingAgentsError lists configured names absent from the active catalogue.
type MissingAgentsError struct{ Names []string }

// Error contains only the deployed names, safe for the creation response.
func (e *MissingAgentsError) Error() string {
	return "Agents missing from the catalogue: " + strings.Join(e.Names, ", ") + "."
}

// Unwrap allows a later retry after catalogue reconciliation.
func (e *MissingAgentsError) Unwrap() error { return apperr.ErrUnavailable }

func (a *TeamAssignment) bindAgents(ids map[string]agents.ID) error {
	var missing []string
	bind := func(member *ExpertAssignment) {
		member.AgentID = ids[member.ID]
		if member.AgentID == (agents.ID{}) {
			missing = append(missing, member.ID)
		}
	}
	bind(&a.Foreman)
	for i := range a.Experts {
		bind(&a.Experts[i])
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return &MissingAgentsError{Names: missing}
	}
	return nil
}

func freezeTeam(team config.Team) TeamAssignment {
	a := TeamAssignment{Name: team.Name, Foreman: ExpertAssignment{ID: team.Foreman}}
	for id, expert := range team.Experts {
		a.Experts = append(a.Experts, ExpertAssignment{ID: id, Description: expert.Description})
	}
	return a
}

// ErrSessionIdentity indicates an allocation that cannot safely serve the assignment.
var ErrSessionIdentity = fmt.Errorf("session does not match the frozen Agent or lacks provenance: %w", apperr.ErrUnavailable)

// Bind verifies the allocated identity and preserves the first session and revision.
func (s *Session) Bind(a Allocation) error {
	if !ValidSessionID(a.SessionID) || a.AgentID == (agents.ID{}) || a.AgentID != s.AgentID || strings.TrimSpace(a.PreparedRevision) == "" {
		return ErrSessionIdentity
	}
	if s.SessionID != "" && (s.SessionID != a.SessionID || s.PreparedRevision != a.PreparedRevision) {
		return apperr.ErrInvalid
	}
	s.SessionID = a.SessionID
	s.PreparedRevision = a.PreparedRevision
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
