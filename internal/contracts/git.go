package contracts

// CandidateRef identifies an exact commit in a Git repository.
type CandidateRef struct {
	Repository    string `json:"repository"`
	BaseCommit    string `json:"base_commit"`
	Commit        string `json:"commit"`
	WorkingBranch string `json:"working_branch"`
}

type CheckoutInput struct {
	Invocation
	Repository    string        `json:"repository,omitempty"`
	BaseBranch    string        `json:"base_branch,omitempty"`
	WorkingBranch string        `json:"working_branch,omitempty"`
	Candidate     *CandidateRef `json:"candidate,omitempty"`
}
type CheckoutResult struct {
	Outcome    string      `json:"outcome"`
	Workspace  WorkspaceID `json:"workspace"`
	BaseCommit string      `json:"base_commit"`
}
type CommitInput struct {
	Invocation
	CommitMessage string `json:"commit_message"`
}
type CommitResult struct {
	Outcome   string       `json:"outcome"`
	Candidate CandidateRef `json:"candidate"`
}
type PushInput struct {
	Invocation
	Candidate CandidateRef `json:"candidate"`
}
type PushResult struct {
	Outcome       string `json:"outcome"`
	Repository    string `json:"repository"`
	WorkingBranch string `json:"working_branch"`
	Commit        string `json:"commit"`
}
type ExportInput struct {
	Invocation
	Candidate CandidateRef `json:"candidate"`
}
type ExportResult struct {
	Outcome string      `json:"outcome"`
	Patch   ArtifactRef `json:"patch"`
}
