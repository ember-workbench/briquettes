package contracts

// PRInput publishes an already-pushed candidate; it never pushes implicitly.
type PRInput struct {
	Invocation
	Candidate  CandidateRef `json:"candidate"`
	BaseBranch string       `json:"base_branch"`
	Title      string       `json:"title"`
	Body       string       `json:"body"`
}
type PRResult struct {
	Outcome string `json:"outcome"`
	URL     string `json:"url"`
}
