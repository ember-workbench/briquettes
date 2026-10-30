package codevisit

// CandidateRef identifies an exact source candidate, its baseline and working branch.
// Completed code steps export this reference only after publishing the candidate.
type CandidateRef struct {
	Repository    string `json:"repository"`
	BaseCommit    string `json:"base_commit"`
	Commit        string `json:"commit"`
	WorkingBranch string `json:"working_branch"`
}

// CandidateTypeName identifies the published code-candidate binding contract.
const CandidateTypeName = "candidate"
