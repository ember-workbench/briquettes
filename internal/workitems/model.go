// Package workitems defines Briquettes's application model, independent of execution providers.
package workitems

import "time"

// Attribution identifies the reported actor and conversation of an operation.
// An identity adapter supplies these values; they do not authenticate a caller.
type Attribution struct {
	Issuer    string `json:"issuer,omitempty"`
	Subject   string `json:"subject,omitempty"`
	ActorName string `json:"actor_name"`
	ActorID   string `json:"actor_id"`
	SessionID string `json:"session_id,omitempty"`
}

// Foreman binds a work item to its owning actor and conversation.
type Foreman struct {
	ActorID   string `json:"actor_id"`
	SessionID string `json:"session_id"`
}

// ExpertRequest records an expert request and the caller who queued it.
// RequestID is the Briquettes-owned handle for the request outcome.
type ExpertRequest struct {
	RequestID string      `json:"request_id"`
	Caller    Attribution `json:"caller"`
}

// ExpertSession groups one expert conversation and its requests.
type ExpertSession struct {
	SessionID string          `json:"session_id"`
	Requests  []ExpertRequest `json:"requests"`
}

// Completion records the foreman's explicit completion of an item.
type Completion struct {
	Summary string      `json:"summary"`
	Caller  Attribution `json:"caller"`
}

// CreateRequest supplies the ticket fields for the caller's conversation.
type CreateRequest struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Repository  string `json:"repository"`
}

// CompleteRequest supplies a summary for the current conversation's work item.
type CompleteRequest struct {
	Summary string `json:"summary"`
}

const (
	// StatusOpen identifies a work item still being coordinated.
	StatusOpen = "open"
	// StatusCompleted identifies an item explicitly completed by its foreman.
	StatusCompleted = "completed"
	// StatusCanceled identifies an item whose coordination was canceled.
	StatusCanceled = "canceled"
)

// Creation supplies ticket fields before resolving the configured repository.
type Creation struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Repository  string `json:"repository"`
}

// Repository is the repository binding frozen into a work item at creation.
type Repository struct {
	Name       string `json:"name"`
	URL        string `json:"url"`
	BaseBranch string `json:"base_branch"`
}

// Sandbox summarizes repository preparation without exposing provider references.
// Readiness is retained preparation state; expiration still bounds live access.
type Sandbox struct {
	Status    string     `json:"status"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Error     string     `json:"error,omitempty"`
}

// WorkItem contains ticket state and conversation references, without transcripts.
// One foreman conversation owns the item; each expert has one continuing session.
type WorkItem struct {
	// CancellationRequested records durable operator intent before cleanup settles.
	CancellationRequested bool                     `json:"cancellation_requested,omitempty"`
	Sandbox               *Sandbox                 `json:"sandbox,omitempty"`
	SandboxCleanup        *SandboxCleanup          `json:"sandbox_cleanup,omitempty"`
	ID                    string                   `json:"id"`
	Title                 string                   `json:"title"`
	Description           string                   `json:"description"`
	Repository            Repository               `json:"repository"`
	Status                string                   `json:"status"`
	Caller                Attribution              `json:"caller"`
	Foreman               Foreman                  `json:"foreman"`
	Experts               map[string]ExpertSession `json:"experts"`
	Completion            *Completion              `json:"completion,omitempty"`
	Summary               string                   `json:"summary,omitempty"`
}
