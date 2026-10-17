package contracts

// PRInput publishes an already-pushed candidate; it never pushes implicitly.
type PRInput struct {
	Invocation
	Candidate  CandidateRef `json:"candidate"`
	BaseBranch string       `json:"base_branch"`
	Title      string       `json:"title"`
	Body       string       `json:"body"`
}

// PRResult exports the reconciled PR URL for later steps and the job’s history.
type PRResult struct {
	Outcome string `json:"outcome"`
	URL     string `json:"url"`
}
