// Package execution owns shared invocation identity, progress, and result history.
// It contains no transport, worker implementation, or configuration-loading code.
package execution

import "regexp"

const IDLengthLimit = 80

var (
	runIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
)

// ValidID reports whether an identifier is safe for job and workspace addressing.
func ValidID(id string) bool {
	return len(id) <= IDLengthLimit && runIDPattern.MatchString(id)
}

// Invocation identifies a logical step visit across retries. An activity attempt
// is deliberately absent: retrying must address the same receipts and Git intent.
type Invocation struct {
	RunID          string `json:"run_id"`
	StepID         string `json:"step_id"`
	Visit          int    `json:"visit"`
	WorkerID       string `json:"worker_id"`
	WorkerRevision string `json:"worker_revision"`
	WorkflowDigest string `json:"workflow_digest"`
}

// GetInvocation exposes the shared identity to typed activity guards.
func (i Invocation) GetInvocation() Invocation { return i }
