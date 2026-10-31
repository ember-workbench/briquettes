package codevisit

const (
	// TypePrepare initializes or explicitly refreshes a selected directory.
	TypePrepare = "workspace.prepare"
	// TypeCommit records local edits as an exact candidate.
	TypeCommit = "git.commit"
	// TypePush publishes the exact candidate supplied by the graph.
	TypePush = "git.push"
	// OutcomeCommitted identifies a newly committed tree.
	OutcomeCommitted = "committed"
	// OutcomeUnchanged identifies an existing HEAD reused without an empty commit.
	OutcomeUnchanged = "unchanged"
	// CheckoutActivity is the Temporal wire name for workspace preparation.
	CheckoutActivity = "CheckoutV1"
	// CommitWorkspaceActivity is the Temporal wire name for accepted-edit commit publication.
	CommitWorkspaceActivity = "CommitWorkspaceV1"
	// PushCandidateActivity is the Temporal wire name for publishing a committed candidate.
	PushCandidateActivity = "PushCandidateV1"
)

// OutcomeCompleted reports successful completion of this domain operation.
const OutcomeCompleted = "completed"

// ValidationErrorType classifies nonretryable invalid Git activity inputs.
const ValidationErrorType = "InvalidGitOperation"
