// Package triage defines the foreman's message and response tool contracts.
package triage

const (
	// MessageLimit bounds one message in bytes.
	MessageLimit    = 1024 * 1024
	responseIDLimit = 1024
	// StatusPending means the expert is still working or awaiting execution.
	StatusPending = "pending"
	// StatusCompleted means an answer is available.
	StatusCompleted = "completed"
	// StatusFailed means the expert could not complete the request.
	StatusFailed = "failed"
	// StatusCanceled means the task was canceled.
	StatusCanceled = "canceled"
	// StatusRejected means the expert rejected the request.
	StatusRejected = "rejected"
	// StatusNeedsInput means the expert requires further input.
	StatusNeedsInput = "needs_input"
	// StatusNeedsAuthentication means the expert requires authentication.
	StatusNeedsAuthentication = "needs_authentication"
)

// MessageRequest supplies only the context the foreman chooses to send.
type MessageRequest struct {
	Message string `json:"message"`
}

// MessageResponse identifies the response the foreman can retrieve later.
type MessageResponse struct {
	ResponseID string `json:"response_id"`
}

// ResponseRequest selects a previously accepted response on the caller's item.
type ResponseRequest struct {
	ResponseID string `json:"response_id"`
}

// Response reports current task state and its free-form answer when available.
// An expert answer is information for the foreman, not an application command.
type Response struct {
	Status   string `json:"status"`
	Response string `json:"response,omitempty"`
}
