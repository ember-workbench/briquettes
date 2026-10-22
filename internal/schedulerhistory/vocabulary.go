// Package schedulerhistory adapts Temporal evidence to neutral factory history.
package schedulerhistory

const (
	SourceFormat                   = "temporal.history"
	SourceVersion                  = "1"
	transformVersion               = 1
	firstHistoryEventID      int64 = 1
	ExecutionStarted               = "execution.started"
	ExecutionCompleted             = "execution.completed"
	ExecutionFailed                = "execution.failed"
	ExecutionCanceled              = "execution.canceled"
	ExecutionTimedOut              = "execution.timed_out"
	ExecutionTerminated            = "execution.terminated"
	ExecutionContinued             = "execution.continued"
	ExecutionCancelRequested       = "execution.cancel_requested"
	ActivityScheduled              = "activity.scheduled"
	ActivityStarted                = "activity.started"
	ActivityCompleted              = "activity.completed"
	ActivityFailed                 = "activity.failed"
	ActivityTimedOut               = "activity.timed_out"
	ActivityCanceled               = "activity.canceled"
	ActivityCancelRequested        = "activity.cancel_requested"
	TimerStarted                   = "timer.started"
	TimerFired                     = "timer.fired"
	TimerCanceled                  = "timer.canceled"
)
