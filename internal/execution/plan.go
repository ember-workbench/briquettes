package execution

// Plan saves the supplied values independently of a run's resolved snapshot.
type Plan struct {
	ID           string            `json:"id"`
	RepositoryID string            `json:"repository"`
	Workflow     string            `json:"workflow"`
	Inputs       map[string]string `json:"inputs"`
}
