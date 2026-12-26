package workitems

import "time"

// SandboxView projects the visible lifecycle without provider credentials.
type SandboxView struct {
	Status    string     `json:"status"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Error     string     `json:"error,omitempty"`
}

// SandboxTemplateView exposes the template identity retained on the work item.
type SandboxTemplateView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ConversationBinding relates a retained session to its assigned role.
type ConversationBinding struct {
	WorkItemID ID
	Session
	IsForeman bool
}

// DelegationRef records a durable delegation.
// DelegationID is Briquettes-owned and remains stable across provider dispatch and continuation.
type DelegationRef struct {
	DelegationID string `json:"delegation_id"`
}

// ExpertSession groups one expert context and its queued delegations.
type ExpertSession struct {
	SessionID   string          `json:"session_id"`
	Delegations []DelegationRef `json:"delegations"`
}

// RepositoryView exposes the repository frozen at creation.
type RepositoryView struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	URL        string `json:"url"`
	BaseBranch string `json:"base_branch"`
}

// ForemanView identifies the coordinating agent and its session.
type ForemanView struct {
	ExpertID  string `json:"expert_id"`
	SessionID string `json:"session_id,omitempty"`
}

// Detail contains ticket state and conversation references, without transcripts.
// A work item has one active Foreman conversation and one continuing session per expert.
type Detail struct {
	// CancellationRequested records durable user intent before cleanup settles.
	CancellationRequested bool                `json:"cancellation_requested,omitempty"`
	SandboxTemplate       SandboxTemplateView `json:"sandbox_template"`
	Sandbox               *SandboxView        `json:"sandbox,omitempty"`
	ID                    string              `json:"id"`
	Team                  string              `json:"team,omitempty"`
	Title                 string              `json:"title"`
	Description           string              `json:"description"`
	Repository            RepositoryView      `json:"repository"`
	Status                string              `json:"status"`
	StatusReason          *StatusReason       `json:"status_reason,omitempty"`

	Foreman ForemanView              `json:"foreman"`
	Experts map[string]ExpertSession `json:"experts"`

	Summary string `json:"summary,omitempty"`
}

// Expert describes a delegation target in the foreman's team.
type Expert struct {
	ID          string `json:"expert_id"`
	Description string `json:"description"`
}
