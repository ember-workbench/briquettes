// Package experts defines the foreman's message and response tool contracts.
package experts

import "slices"

const (
	// MessageLimit bounds one message in bytes.
	MessageLimit = 1024 * 1024
	taskIDLimit  = 1024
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

// Expert describes a delegation target in the foreman's team.
type Expert struct {
	ID          string `json:"expert_id"`
	Description string `json:"description"`
}

// MessageRequest selects an expert and supplies foreman-selected content.
// TaskID optionally continues an existing task owned by that expert.
type MessageRequest struct {
	ExpertID string `json:"expert_id"`
	Message  string `json:"message"`
	TaskID   string `json:"task_id,omitempty"`
}

// MessageResponse identifies a durably queued task by its task identifier.
type MessageResponse struct {
	TaskID string `json:"task_id"`
}

// ResponseRequest selects a previously queued task on the caller's item.
type ResponseRequest struct {
	TaskID string `json:"task_id"`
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
	// Spec clarifies requirements and proposes specifications.
	Spec Role = "spec"
	// Implement reasons about implementation requests and proposed changes.
	Implement Role = "implement"
	// Review evaluates supplied changes and reports findings.
	Review Role = "review"
	// Platform investigates infrastructure and observability questions.
	Platform Role = "platform"
)

// Roles returns all supported expert roles in stable registration order.
// The caller owns the returned slice.
func Roles() []Role { return []Role{Spec, Implement, Review, Platform} }

// ValidRole reports whether role is a supported expert responsibility.
func ValidRole(role Role) bool { return slices.Contains(Roles(), role) }
