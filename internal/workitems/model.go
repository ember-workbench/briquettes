// Package workitems defines Briquettes's application model, independent of execution providers.
package workitems

const (
	StatusOpen            = "open"
	StatusCompleted       = "completed"
	AssignmentOutstanding = "outstanding"
	AssignmentCompleted   = "completed"
	ActionDelegate        = "delegate"
	ActionComplete        = "complete"
)

type Submission struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Repository  string `json:"repository"`
}

type Repository struct {
	Name       string `json:"name"`
	URL        string `json:"url"`
	BaseBranch string `json:"base_branch"`
}

type Report struct {
	Summary string `json:"summary"`
}

// ForemanResult is one orchestration decision returned at the end of a turn.
type ForemanResult struct {
	Action       string `json:"action"`
	Agent        string `json:"agent,omitempty"`
	Instructions string `json:"instructions,omitempty"`
	Summary      string `json:"summary,omitempty"`
}

type Delegation struct {
	ID           string  `json:"id"`
	InvocationID string  `json:"invocation_id"`
	Agent        string  `json:"agent"`
	Instructions string  `json:"instructions"`
	Status       string  `json:"status"`
	Result       *Report `json:"result,omitempty"`
}

type WorkItem struct {
	ID          string       `json:"id"`
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Repository  Repository   `json:"repository"`
	Status      string       `json:"status"`
	Delegations []Delegation `json:"delegations"`
	Summary     string       `json:"summary,omitempty"`
}
