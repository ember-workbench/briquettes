// Package experts defines the foreman's message and response tool contracts.
package experts

const (
	// MessageLimit bounds one message in bytes.
	MessageLimit   = 1024 * 1024
	requestIDLimit = 1024
	// StatusPending means the request is queued or the expert is still working.
	StatusPending = "pending"
	// StatusCompleted means an answer is available.
	StatusCompleted = "completed"
	// StatusFailed means dispatch failed or the expert could not complete the request.
	StatusFailed = "failed"
	// StatusDispatchUnconfirmed means delivery could not be verified and the expert may have started.
	StatusDispatchUnconfirmed = "dispatch_unconfirmed"
	// StatusCanceled means the task was canceled.
	StatusCanceled = "canceled"
	// StatusRejected means the expert rejected the request.
	StatusRejected = "rejected"
	// StatusNeedsInput means the expert requires further input.
	StatusNeedsInput = "needs_input"
	// StatusNeedsAuthentication means the expert requires authentication.
	StatusNeedsAuthentication = "needs_authentication"
)

// MessageRequest supplies foreman-selected content and optionally targets an existing request.
type MessageRequest struct {
	Message   string `json:"message"`
	RequestID string `json:"request_id,omitempty"`
}

// MessageResponse identifies a durably queued request by its response handle.
type MessageResponse struct {
	RequestID string `json:"request_id"`
}

// ResponseRequest selects a previously queued request on the caller's item.
type ResponseRequest struct {
	RequestID string `json:"request_id"`
}

// Response reports the request outcome and its free-form answer when available.
// An expert answer is information for the foreman, not an application command.
type Response struct {
	Status   string `json:"status"`
	Response string `json:"response,omitempty"`
	// Error explains a Briquettes dispatch failure, independently of expert content.
	Error string `json:"error,omitempty"`
}

// Role identifies an expert's responsibility independently of its deployed agent.
type Role string

const (
	// Triage assesses requests and identifies useful next steps.
	Triage Role = "triage"
	// Researcher answers bounded questions using supplied evidence.
	Researcher Role = "researcher"
	// Spec clarifies requirements and proposes specifications.
	Spec Role = "spec"
	// Implement reasons about implementation requests and proposed changes.
	Implement Role = "implement"
	// Review evaluates supplied changes and reports findings.
	Review Role = "review"
)

// Roles returns all supported expert roles in stable registration order.
// The caller owns the returned slice.
func Roles() []Role { return []Role{Triage, Researcher, Spec, Implement, Review} }

// ValidRole reports whether role is a supported expert responsibility.
func ValidRole(role Role) bool {
	switch role {
	case Triage, Researcher, Spec, Implement, Review:
		return true
	}
	return false
}
