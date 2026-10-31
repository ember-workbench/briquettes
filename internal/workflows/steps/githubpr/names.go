package githubpr

const (
	// Type creates or reconciles a candidate pull request.
	Type = "github.pr.create"
	// ActivityName is the registered Temporal wire name for this step's activity.
	ActivityName = "CreateGitHubPRV1"
)

// OutcomeCompleted reports successful completion of this domain operation.
const OutcomeCompleted = "completed"
