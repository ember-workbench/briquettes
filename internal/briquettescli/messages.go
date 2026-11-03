package briquettescli

type startRequest struct {
	RepositoryID string            `json:"repository"`
	ID           string            `json:"execution_id,omitempty"`
	Workflow     string            `json:"workflow,omitempty"`
	Inputs       map[string]string `json:"inputs,omitempty"`
}
type startAcceptance struct {
	ExecutionID string `json:"execution_id"`
	PlanID      string `json:"plan_id"`
	StatusURL   string `json:"status_url"`
}
