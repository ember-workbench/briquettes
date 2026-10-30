package plans

// Plan saves the supplied values independently of an execution's resolved snapshot.
type Plan struct {
	ID           string            `json:"id"`
	RepositoryID string            `json:"repository"`
	Workflow     string            `json:"workflow"`
	Inputs       map[string]string `json:"inputs"`
}
