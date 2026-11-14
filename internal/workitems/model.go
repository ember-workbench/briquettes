// Package workitems defines Briquettes's application model, independent of execution providers.
package workitems

const (
	// StatusOpen identifies a work item still being coordinated.
	StatusOpen = "open"
	// StatusCompleted identifies an item explicitly completed by its foreman.
	StatusCompleted = "completed"
	// AssignmentOutstanding identifies a delegation awaiting a validated report.
	AssignmentOutstanding = "outstanding"
	// AssignmentCompleted identifies a delegation with an attached report.
	AssignmentCompleted = "completed"
	// ActionDelegate requests dispatch to an agent from the captured allowed set.
	ActionDelegate = "delegate"
	// ActionComplete requests completion of the work item with a final summary.
	ActionComplete = "complete"
)

// Submission is a caller's request before repository resolution and ID allocation.
// Repository names a configured repository; it is not a URL.
type Submission struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Repository  string `json:"repository"`
}

// Repository is the repository binding frozen into a work item at submission.
// Later configuration changes do not change this binding.
type Repository struct {
	Name       string `json:"name"`
	URL        string `json:"url"`
	BaseBranch string `json:"base_branch"`
}

// Report is the application result returned by a delegated agent.
// It describes the outcome; execution transcripts remain in kagent.
type Report struct {
	Summary string `json:"summary"`
}

// ForemanResult is exactly one orchestration decision returned at the end of a turn.
// A delegate decision uses Agent and Instructions; a complete decision uses Summary.
// Briquettes executes the decision after validating the result contract.
type ForemanResult struct {
	Action       string `json:"action"`
	Agent        string `json:"agent,omitempty"`
	Instructions string `json:"instructions,omitempty"`
	Summary      string `json:"summary,omitempty"`
}

// Delegation records an assignment and its latest state, not an individual event.
// ID identifies the assignment; InvocationID identifies its dispatched agent turn.
// Agent is a logical configured name, never a provider resource reference.
// Result is nil until a validated report is attached to this same entry.
type Delegation struct {
	ID           string  `json:"id"`
	InvocationID string  `json:"invocation_id"`
	Agent        string  `json:"agent"`
	Instructions string  `json:"instructions"`
	Status       string  `json:"status"`
	Result       *Report `json:"result,omitempty"`
}

// WorkItem is the public application state owned by one Temporal workflow.
// Delegations are appended on assignment and updated in place on completion.
// Summary is populated when the foreman completes the item. Provider identities
// and execution bookkeeping remain separate private workflow state.
type WorkItem struct {
	ID          string       `json:"id"`
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Repository  Repository   `json:"repository"`
	Status      string       `json:"status"`
	Delegations []Delegation `json:"delegations"`
	Summary     string       `json:"summary,omitempty"`
}
