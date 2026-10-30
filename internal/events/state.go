package events

const (
	// StateWaiting identifies the observed waiting lifecycle state.
	StateWaiting = "waiting"
	// StateQueued identifies the observed queued lifecycle state.
	StateQueued = "queued"
	// StateUnknown identifies the observed unknown lifecycle state.
	StateUnknown = "unknown"
	// StateRunning identifies the observed running lifecycle state.
	StateRunning = "running"
	// StateCompleted identifies the observed completed lifecycle state.
	StateCompleted = "completed"
	// StateFailed identifies the observed failed lifecycle state.
	StateFailed = "failed"
	// StateCanceled identifies the observed canceled lifecycle state.
	StateCanceled = "canceled"
	// StateTimedOut identifies the observed timed out lifecycle state.
	StateTimedOut = "timed_out"
	// StateTerminated identifies the observed terminated lifecycle state.
	StateTerminated = "terminated"
	// StateContinued identifies the observed continued lifecycle state.
	StateContinued = "continued"
	// CollectionCollecting marks Temporal collection as collecting.
	CollectionCollecting = "collecting"
	// CollectionComplete marks Temporal collection as complete.
	CollectionComplete = "complete"
	// CollectionUnavailable marks Temporal collection as unavailable.
	CollectionUnavailable = "unavailable"
)
