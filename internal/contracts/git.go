package contracts

import "strings"

// CandidateRef identifies an exact commit in a Git repository.
type CandidateRef struct {
	Repository    string `json:"repository"`
	BaseCommit    string `json:"base_commit"`
	Commit        string `json:"commit"`
	WorkingBranch string `json:"working_branch"`
}

type CheckoutInput struct {
	Invocation
	Workspace     WorkspaceID   `json:"workspace"`
	Repository    string        `json:"repository,omitempty"`
	BaseBranch    string        `json:"base_branch,omitempty"`
	WorkingBranch string        `json:"working_branch,omitempty"`
	Candidate     *CandidateRef `json:"candidate,omitempty"`
}
type CheckoutResult struct {
	Outcome   string       `json:"outcome"`
	Workspace WorkspaceID  `json:"workspace"`
	Candidate CandidateRef `json:"candidate"`
}
type CommitInput struct {
	Invocation
	Workspace     WorkspaceID `json:"workspace"`
	CommitMessage string      `json:"commit_message"`
}
type CommitResult struct {
	Outcome   string       `json:"outcome"`
	Candidate CandidateRef `json:"candidate"`
}
type PushInput struct {
	Invocation
	Workspace WorkspaceID  `json:"workspace"`
	Candidate CandidateRef `json:"candidate"`
}
type PushResult struct {
	Outcome       string `json:"outcome"`
	Repository    string `json:"repository"`
	WorkingBranch string `json:"working_branch"`
	Commit        string `json:"commit"`
}

// ValidBranch mirrors Git's branch-ref restrictions without invoking a process
// while loading workflow configuration.
func ValidBranch(value string) bool {
	if value == "" || value == "HEAD" || strings.HasPrefix(value, "-") || strings.HasPrefix(value, "/") || strings.HasSuffix(value, "/") || strings.HasSuffix(value, ".") || strings.Contains(value, "..") || strings.Contains(value, "@{") || strings.Contains(value, "//") {
		return false
	}
	for _, r := range value {
		if r <= 32 || r == 127 || strings.ContainsRune(`~^:?*[\`, r) {
			return false
		}
	}
	for _, part := range strings.Split(value, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

const (
	GitBranchRefPrefix = "refs/heads/"
	GitSHA1HexLength   = 40
	GitSHA256HexLength = 64
)
