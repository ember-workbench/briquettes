// Package steps owns step contracts, bindings, registration and invocation identity.
// It contains no transport, worker implementation, or configuration-loading code.
package steps

import "regexp"

// IDLengthLimit bounds application and invocation identifiers used in addressing.
const IDLengthLimit = 80

var (
	idPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
)

// ValidID reports whether an identifier is safe for job and workspace addressing.
func ValidID(id string) bool {
	return len(id) <= IDLengthLimit && idPattern.MatchString(id)
}

// Invocation identifies a logical step visit across retries. An activity attempt
// is deliberately absent: retrying must address the same receipts and Git intent.
type Invocation struct {
	ExecutionID    string `json:"execution_id"`
	StepID         string `json:"step_id"`
	Visit          int    `json:"visit"`
	WorkerID       string `json:"worker_id"`
	WorkerRevision string `json:"worker_revision"`
	WorkflowDigest string `json:"workflow_digest"`
}

// GetInvocation exposes the shared identity to typed activity guards.
func (i Invocation) GetInvocation() Invocation { return i }
