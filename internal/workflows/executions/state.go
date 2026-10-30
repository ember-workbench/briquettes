package executions

const (
	// StateRunning identifies the observed running lifecycle state.
	StateRunning = "running"
	// StateCompleted identifies the observed completed lifecycle state.
	StateCompleted = "completed"
	// StateFailed identifies the observed failed lifecycle state.
	StateFailed = "failed"
	// StateTimedOut identifies the observed timed out lifecycle state.
	StateTimedOut = "timed_out"
	// StateCanceled identifies the observed canceled lifecycle state.
	StateCanceled = "canceled"
	// StateTerminated identifies the observed terminated lifecycle state.
	StateTerminated = "terminated"
)
