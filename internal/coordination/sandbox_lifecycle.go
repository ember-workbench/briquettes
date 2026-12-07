package coordination

import (
	"time"

	"github.com/ember-workbench/briquettes/internal/sandboxes"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

type sandboxCleanupOutcome int

const (
	sandboxCleanupUnknown sandboxCleanupOutcome = iota
	sandboxDeletionConfirmed
	sandboxPreparationUnsettled
	sandboxIdentityMissing
	sandboxDeletionUnconfirmed
)

// acceptSandboxRequest joins every existing summary, including failed or unknown
// states. Admission validation and launching preparation belong to the workflow.
func acceptSandboxRequest(item *workitems.WorkItem) bool {
	if item.Sandbox != nil {
		return false
	}
	item.Sandbox = &workitems.Sandbox{Status: sandboxes.StatusPreparing}
	return true
}

// settleSandboxPreparation suppresses late results after closure. Metadata is
// observed separately, before this event, so cleanup can retain a late identity.
func settleSandboxPreparation(item *workitems.WorkItem, active bool, err error, failure string) bool {
	if !active || item.Sandbox.Status != sandboxes.StatusPreparing {
		return false
	}
	if err == nil {
		item.Sandbox.Status = sandboxes.StatusPrepared
	} else {
		item.Sandbox.Status = sandboxes.StatusError
		item.Sandbox.Error = failure
	}
	return true
}

func expireSandboxReadiness(item *workitems.WorkItem, expiresAt, now time.Time) {
	if item.Sandbox.Status == sandboxes.StatusPrepared && !expiresAt.After(now) {
		item.Sandbox.Status = sandboxes.StatusError
		item.Sandbox.Error = "Sandbox expired before its readiness message could be delivered."
	}
}

func markSandboxDeleting(item *workitems.WorkItem) {
	if item.Sandbox == nil {
		return
	}
	switch item.Sandbox.Status {
	case sandboxes.StatusPreparing, sandboxes.StatusPrepared, sandboxes.StatusError:
		item.Sandbox.Status = sandboxes.StatusDeleting
		item.Sandbox.Error = ""
	}
}

func beginSandboxCleanup(item *workitems.WorkItem) bool {
	if item.Sandbox == nil || item.Sandbox.Status == sandboxes.StatusDeleted {
		return false
	}
	markSandboxDeleting(item)
	return true
}

// settleSandboxCleanup deliberately accepts empty and unknown incoming statuses.
// Only cleanup entry has a terminal-state guard; confirmed deletion preserves any
// error that begin-closure did not clear.
func settleSandboxCleanup(item *workitems.WorkItem, outcome sandboxCleanupOutcome) {
	var failure string
	switch outcome {
	case sandboxDeletionConfirmed:
		item.Sandbox.Status = sandboxes.StatusDeleted
		return
	case sandboxPreparationUnsettled:
		failure = "Sandbox preparation did not settle; deletion was not attempted. Recorded expiration still applies."
	case sandboxIdentityMissing:
		failure = "Sandbox creation returned no identity; deletion was not attempted. Recorded expiration still applies."
	case sandboxDeletionUnconfirmed:
		failure = "Sandbox deletion could not be confirmed within the cleanup policy. Recorded expiration still applies."
	default:
		return
	}
	item.Sandbox.Status = sandboxes.StatusError
	item.Sandbox.Error = failure
}
