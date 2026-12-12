package coordination

import (
	"slices"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const (
	cancelRequestsActivity          = "CancelRequests"
	cancellationDrainTimeout        = 2 * time.Minute
	cancellationConversationTimeout = time.Minute
	cancellationMaxAttempts         = 3
)

// cancelWorkItemRequests drains dispatches before canceling requests in the
// foreman and expert conversations. The disconnected scope only performs bounded
// cleanup;
// the caller retains cancellation as the workflow result even on provider failure.
func cancelWorkItemRequests(ctx workflow.Context, item *workitems.WorkItem, drained func() bool) {
	cleanupCtx, cancel := workflow.NewDisconnectedContext(ctx)
	defer cancel()
	logger := workflow.GetLogger(cleanupCtx)
	settled, err := workflow.AwaitWithTimeout(cleanupCtx, cancellationDrainTimeout, drained)
	if err != nil || !settled {
		logger.Error("request dispatches did not settle before cancellation cleanup", "work_item_id", item.ID, "error", err)
	}
	cleanupCtx = workflow.WithActivityOptions(cleanupCtx, workflow.ActivityOptions{
		StartToCloseTimeout: activityTimeout, ScheduleToCloseTimeout: cancellationConversationTimeout,
		RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: cancellationMaxAttempts, InitialInterval: retryInitialInterval},
	})
	// Sorted, unique conversation IDs keep workflow commands deterministic and avoid
	// duplicate cancellation when more than one role references a conversation.
	conversations := []string{item.Foreman.SessionID}
	for _, expert := range item.Experts {
		if expert.SessionID != "" {
			conversations = append(conversations, expert.SessionID)
		}
	}
	slices.Sort(conversations)
	conversations = slices.Compact(conversations)
	pending := make([]workflow.Future, 0, len(conversations))
	for _, conversationID := range conversations {
		pending = append(pending, workflow.ExecuteActivity(cleanupCtx, cancelRequestsActivity, item.ID, conversationID))
	}
	for index, future := range pending {
		if err := future.Get(cleanupCtx, nil); err != nil {
			logger.Error("request cancellation failed", "work_item_id", item.ID, logging.ContextID, conversations[index], "error", err)
		}
	}
}
