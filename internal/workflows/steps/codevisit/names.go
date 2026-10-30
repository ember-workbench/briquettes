package codevisit

const (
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
