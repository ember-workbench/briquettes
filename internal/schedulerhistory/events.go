package schedulerhistory

import (
	"github.com/ember-workbench/briquettes/internal/history"
	enumspb "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
)

func eventKind(event enumspb.EventType) string {
	return map[enumspb.EventType]string{
		enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_STARTED:          ExecutionStarted,
		enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_COMPLETED:        ExecutionCompleted,
		enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_FAILED:           ExecutionFailed,
		enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_CANCELED:         ExecutionCanceled,
		enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_TIMED_OUT:        ExecutionTimedOut,
		enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_TERMINATED:       ExecutionTerminated,
		enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_CONTINUED_AS_NEW: ExecutionContinued,
		enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_CANCEL_REQUESTED: ExecutionCancelRequested,
		enumspb.EVENT_TYPE_ACTIVITY_TASK_SCHEDULED:             ActivityScheduled,
		enumspb.EVENT_TYPE_ACTIVITY_TASK_STARTED:               ActivityStarted,
		enumspb.EVENT_TYPE_ACTIVITY_TASK_COMPLETED:             ActivityCompleted,
		enumspb.EVENT_TYPE_ACTIVITY_TASK_FAILED:                ActivityFailed,
		enumspb.EVENT_TYPE_ACTIVITY_TASK_TIMED_OUT:             ActivityTimedOut,
		enumspb.EVENT_TYPE_ACTIVITY_TASK_CANCELED:              ActivityCanceled,
		enumspb.EVENT_TYPE_ACTIVITY_TASK_CANCEL_REQUESTED:      ActivityCancelRequested,
		enumspb.EVENT_TYPE_TIMER_STARTED:                       TimerStarted,
		enumspb.EVENT_TYPE_TIMER_FIRED:                         TimerFired,
		enumspb.EVENT_TYPE_TIMER_CANCELED:                      TimerCanceled,
	}[event]
}

func executionState(event enumspb.EventType) string {
	switch event {
	case enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_STARTED:
		return history.StateRunning
	case enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_COMPLETED:
		return history.StateCompleted
	case enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_CANCELED:
		return history.StateCanceled
	case enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_TIMED_OUT:
		return history.StateTimedOut
	case enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_TERMINATED:
		return history.StateTerminated
	case enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_CONTINUED_AS_NEW:
		return history.StateContinued
	default:
		return history.StateFailed
	}
}

func activityState(event enumspb.EventType) string {
	switch event {
	case enumspb.EVENT_TYPE_ACTIVITY_TASK_STARTED:
		return history.StateRunning
	case enumspb.EVENT_TYPE_ACTIVITY_TASK_COMPLETED:
		return history.StateCompleted
	case enumspb.EVENT_TYPE_ACTIVITY_TASK_CANCELED:
		return history.StateCanceled
	case enumspb.EVENT_TYPE_ACTIVITY_TASK_TIMED_OUT:
		return history.StateTimedOut
	default:
		return history.StateFailed
	}
}

func activityReferences(event *historypb.HistoryEvent) (scheduled, started int64, attempt int, activity bool) {
	switch event.EventType {
	case enumspb.EVENT_TYPE_ACTIVITY_TASK_SCHEDULED:
		return event.EventId, 0, 0, true
	case enumspb.EVENT_TYPE_ACTIVITY_TASK_STARTED:
		attrs := event.GetActivityTaskStartedEventAttributes()
		return attrs.GetScheduledEventId(), 0, int(attrs.GetAttempt()), true
	case enumspb.EVENT_TYPE_ACTIVITY_TASK_COMPLETED:
		attrs := event.GetActivityTaskCompletedEventAttributes()
		return attrs.GetScheduledEventId(), attrs.GetStartedEventId(), 0, true
	case enumspb.EVENT_TYPE_ACTIVITY_TASK_FAILED:
		attrs := event.GetActivityTaskFailedEventAttributes()
		return attrs.GetScheduledEventId(), attrs.GetStartedEventId(), 0, true
	case enumspb.EVENT_TYPE_ACTIVITY_TASK_TIMED_OUT:
		attrs := event.GetActivityTaskTimedOutEventAttributes()
		return attrs.GetScheduledEventId(), attrs.GetStartedEventId(), 0, true
	case enumspb.EVENT_TYPE_ACTIVITY_TASK_CANCELED:
		attrs := event.GetActivityTaskCanceledEventAttributes()
		return attrs.GetScheduledEventId(), attrs.GetStartedEventId(), 0, true
	case enumspb.EVENT_TYPE_ACTIVITY_TASK_CANCEL_REQUESTED:
		attrs := event.GetActivityTaskCancelRequestedEventAttributes()
		return attrs.GetScheduledEventId(), 0, 0, true
	default:
		return 0, 0, 0, false
	}
}
