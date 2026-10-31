// Package temporal collects and interprets Temporal workflow and activity events.
package temporal

const (
	// SourceFormat identifies retained Temporal history originals.
	SourceFormat = "temporal.history"
	// SourceVersion identifies the retained Temporal source payload format version.
	SourceVersion                   = "1"
	transformVersion                = 3
	firstHistoryEventID       int64 = 1
	sessionCreationActivity         = "internalSessionCreationActivity"
	sessionCompletionActivity       = "internalSessionCompletionActivity"
	// ExecutionStarted identifies the normalized execution started event derived from Temporal.
	ExecutionStarted = "execution.started"
	// ExecutionCompleted identifies the normalized execution completed event derived from Temporal.
	ExecutionCompleted = "execution.completed"
	// ExecutionFailed identifies the normalized execution failed event derived from Temporal.
	ExecutionFailed = "execution.failed"
	// ExecutionCanceled identifies the normalized execution canceled event derived from Temporal.
	ExecutionCanceled = "execution.canceled"
	// ExecutionTimedOut identifies the normalized execution timed out event derived from Temporal.
	ExecutionTimedOut = "execution.timed_out"
	// ExecutionTerminated identifies the normalized execution terminated event derived from Temporal.
	ExecutionTerminated = "execution.terminated"
	// ExecutionContinued identifies the normalized execution continued event derived from Temporal.
	ExecutionContinued = "execution.continued"
	// ExecutionCancelRequested identifies the normalized execution cancel requested event derived from Temporal.
	ExecutionCancelRequested = "execution.cancel_requested"
	// ActivityScheduled identifies the normalized activity scheduled event derived from Temporal.
	ActivityScheduled = "activity.scheduled"
	// ActivityStarted identifies the normalized activity started event derived from Temporal.
	ActivityStarted = "activity.started"
	// ActivityCompleted identifies the normalized activity completed event derived from Temporal.
	ActivityCompleted = "activity.completed"
	// ActivityFailed identifies the normalized activity failed event derived from Temporal.
	ActivityFailed = "activity.failed"
	// ActivityTimedOut identifies the normalized activity timed out event derived from Temporal.
	ActivityTimedOut = "activity.timed_out"
	// ActivityCanceled identifies the normalized activity canceled event derived from Temporal.
	ActivityCanceled = "activity.canceled"
	// ActivityCancelRequested identifies the normalized activity cancel requested event derived from Temporal.
	ActivityCancelRequested = "activity.cancel_requested"
	// TimerStarted identifies the normalized timer started event derived from Temporal.
	TimerStarted = "timer.started"
	// TimerFired identifies the normalized timer fired event derived from Temporal.
	TimerFired = "timer.fired"
	// TimerCanceled identifies the normalized timer canceled event derived from Temporal.
	TimerCanceled = "timer.canceled"
)
