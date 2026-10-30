package githubci

const (
	// Operation inspects GitHub checks for an exact candidate commit.
	Operation = "github.ci.inspect"
	// OutcomePending identifies checks that are not yet complete or have not been reported.
	OutcomePending = "pending"
	// OutcomePassed identifies a successful exact-candidate CI decision.
	OutcomePassed = "passed"
	// OutcomeFailed identifies a failed exact-candidate CI decision.
	OutcomeFailed = "failed"
	// ActivityName is the registered Temporal wire name for this step's activity.
	ActivityName = "InspectGitHubCIV1"
)
