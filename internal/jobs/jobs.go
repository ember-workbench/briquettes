// Package jobs defines durable work scheduled by work-item operations.
package jobs

import (
	"context"
	"time"
)

// Args identifies a durable operation by its queue name.
type Args interface{ Kind() string }

// RetryAfter asks the worker to reschedule without consuming a failure attempt.
type RetryAfter time.Duration

func (d RetryAfter) Error() string { return "retry after " + time.Duration(d).String() }

// Dispatch sends an expert message in submission order.
type Dispatch struct {
	ItemID, DelegationID, MessageID, Message string
	ExpertID                                 string
}

// Kind returns the durable queue identifier.
func (Dispatch) Kind() string { return "dispatch_expert" }

// StartForeman starts the conversation for one newly reserved item.
type StartForeman struct {
	ItemID string `json:"work_item_id"`
}

// Kind returns the durable queue identifier.
func (StartForeman) Kind() string { return "start_foreman" }

// CancelConversations stops outstanding conversations after closure.
type CancelConversations struct{ ItemID string }

// Kind returns the durable queue identifier.
func (CancelConversations) Kind() string { return "cancel_conversations" }

// PrepareSandbox prepares a sandbox for an open work item.
type PrepareSandbox struct{ ItemID string }

// Kind returns the durable queue identifier.
func (PrepareSandbox) Kind() string { return "prepare_sandbox" }

// DeleteSandbox cleans up a closed work item’s sandbox.
type DeleteSandbox struct{ ItemID string }

// Kind returns the durable queue identifier.
func (DeleteSandbox) Kind() string { return "delete_sandbox" }

// ProcessExpertResponseEvent identifies a saved webhook for independent processing.
type ProcessExpertResponseEvent struct{ EventID string }

// Kind returns the durable queue identifier.
func (ProcessExpertResponseEvent) Kind() string { return "process_expert_response_event" }

// NotifyForeman delivers a response or sandbox update to the foreman.
type NotifyForeman struct {
	WorkItemID, DelegationID, EventID string
	ExpertID, Status, Error           string
}

// Kind returns the durable queue identifier.
func (NotifyForeman) Kind() string { return "notify_foreman" }

// Scheduler inserts durable work in the transaction carried by ctx.
type Scheduler interface {
	Insert(context.Context, Args) error
}

// SyncRepositories refreshes the repository catalogue.
type SyncRepositories struct{}

// Kind returns the durable queue identifier.
func (SyncRepositories) Kind() string { return "sync_repositories" }
