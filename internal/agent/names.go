package agent

const (
	// Operation invokes a typed implementation, review, or report handler.
	Operation               = "agent.run"
	OutcomeApproved         = "approved"
	OutcomeChangesRequested = "changes_requested"
	ImplementActivity       = "ImplementV1"
	AgentReviewActivity     = "ReviewV1"
	ReportActivity          = "ReportV1"
)

// OutcomeCompleted reports successful completion of this domain operation.
const OutcomeCompleted = "completed"
