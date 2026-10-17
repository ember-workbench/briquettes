package contracts

// CandidateRef is the versioned portable candidate, distinct from the legacy
// Candidate whose Repo field points at a shared local directory.
type CandidateRef struct {
	Repository    string      `json:"repository"`
	BaseCommit    string      `json:"base_commit"`
	Commit        string      `json:"commit"`
	WorkingBranch string      `json:"working_branch"`
	GitArtifact   ArtifactRef `json:"git_artifact"`
}

type PrepareInput struct {
	Invocation
	Repository    string `json:"repository"`
	BaseBranch    string `json:"base_branch"`
	WorkingBranch string `json:"working_branch"`
}
type PrepareResult struct {
	Outcome    string      `json:"outcome"`
	Workspace  WorkspaceID `json:"workspace"`
	BaseCommit string      `json:"base_commit"`
}
type CommitInput struct {
	Invocation
	Checkpoint    ArtifactRef `json:"checkpoint"`
	CommitMessage string      `json:"commit_message"`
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
