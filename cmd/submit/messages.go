package main

type submitRequest struct {
	RepositoryID string            `json:"repository"`
	ID           string            `json:"execution_id,omitempty"`
	Workflow     string            `json:"workflow,omitempty"`
	Inputs       map[string]string `json:"inputs,omitempty"`
}
type submitAcceptance struct {
	ExecutionID string `json:"execution_id"`
	PlanID      string `json:"plan_id"`
	StatusURL   string `json:"status_url"`
}

const (
	flagWorkflow         = "workflow"
	flagRepository       = "repository"
	inputTaskTitle       = "task_title"
	inputTaskDescription = "task_description"
	inputIssueURL        = "issue_url"
	inputWorkingBranch   = "working_branch"
)
