package githubci

import stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"

// GitHub's external check vocabulary is independent of normalized workflow outcomes.
const (
	checkStatusQueued        = "queued"
	checkStatusInProgress    = "in_progress"
	checkStatusPending       = "pending"
	checkStatusWaiting       = "waiting"
	checkStatusRequested     = "requested"
	checkStatusCompleted     = "completed"
	conclusionSuccess        = "success"
	conclusionFailure        = "failure"
	conclusionNeutral        = "neutral"
	conclusionCancelled      = "cancelled"
	conclusionSkipped        = "skipped"
	conclusionTimedOut       = "timed_out"
	conclusionActionRequired = "action_required"
	conclusionStale          = "stale"
	conclusionStartupFailure = "startup_failure"
	commitStatusSuccess      = "success"
	commitStatusPending      = "pending"
	commitStatusFailure      = "failure"
	commitStatusError        = "error"
)

// Presentation budgets remain independent even where current byte limits match.
const (
	diagnosticNameLimit        = 512
	diagnosticPathLimit        = 512
	diagnosticTitleLimit       = 1024
	diagnosticSummaryLimit     = 2048
	diagnosticDescriptionLimit = 2048
	annotationMessageLimit     = 2048
	checkTextLimit             = 8192
	failedLogExcerptLimit      = 8192
	failureDiagnosticsLimit    = 8192
	publicCheckNameLimit       = 1024
	checkURLLimit              = 2048
	failureFeedbackLimit       = 8 * 1024
	enrichedFeedbackLimit      = 12 * 1024
	resultPresentationHeadroom = 4 * 1024
	resultPresentationLimit    = stepcontract.ResultLimit - resultPresentationHeadroom
	truncationLabel            = "[truncated]"
	truncationMarker           = "\n" + truncationLabel
)

// apiPageSize is the requested GitHub REST pagination limit.
const apiPageSize = 100
