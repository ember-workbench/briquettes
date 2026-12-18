// Package delegations coordinates expert requests, delivery and response events.
package delegations

import (
	"fmt"
	"strings"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/config"
)

const (
	// MessageLimit bounds one message in bytes.
	MessageLimit = 1024 * 1024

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

// MessageRequest selects an expert and supplies foreman-selected content.
// DelegationID optionally continues an existing task owned by that expert.
type MessageRequest struct {
	ExpertID     string `json:"expert_id"`
	Message      string `json:"message"`
	DelegationID ID     `json:"delegation_id,omitempty"`
}

// ResponseRequest selects a previously queued delegation on the caller's item.
type ResponseRequest struct {
	DelegationID ID `json:"delegation_id"`
}

// Response reports the request outcome and its free-form answer when available.
// An expert answer is information for the foreman, not an application command.
type Response struct {
	Status   string `json:"status"`
	Response string `json:"response,omitempty"`
	// Error explains a Briquettes dispatch failure, independently of expert content.
	Error string `json:"error,omitempty"`
}

// Delegation holds private provider routing and dispatch results.
type Delegation struct {
	ExpertID                             string
	Status, Error, ProviderID, SessionID string
}

// SendRequest sends a foreman-supplied message. MessageID correlates the dispatch
// and identifies the A2A input; SessionID continues an existing conversation.
// TaskID targets an existing nonterminal task. DelegationID retains webhook routing
// independently of the per-send MessageID. ResponseWebhookURL registers notifications.
type SendRequest struct {
	Target                                    config.AgentRef
	WorkItemID, MessageID, Message, SessionID string
	TaskID, DelegationID                      string
	ResponseWebhookURL                        string
}

// TaskRef contains provider identities returned when a message is accepted.
type TaskRef struct{ TaskID, SessionID string }

// TaskRequest fetches one accepted task, using retained references for routing.
type TaskRequest struct {
	Target     config.AgentRef
	WorkItemID string
	Ref        TaskRef
}

// TaskSnapshot contains normalized status and the task's available answer.
// Result is free-form content, not an application mutation or JSON contract.
type TaskSnapshot struct {
	Status string
	Result []byte
}

// ValidateMessage requires an expert identifier and nonblank, bounded message content.
func ValidateMessage(r MessageRequest) error {
	if strings.TrimSpace(r.ExpertID) == "" {
		return fmt.Errorf("expert_id required: %w", apperr.ErrInvalid)
	}
	if strings.TrimSpace(r.Message) == "" || len(r.Message) > MessageLimit {
		return fmt.Errorf("message must be nonblank and bounded: %w", apperr.ErrInvalid)
	}
	if r.DelegationID != "" && !r.DelegationID.Valid() {
		return fmt.Errorf("invalid delegation_id: %w", apperr.ErrInvalid)
	}
	return nil
}

// ValidateResponse requires a valid delegation ID; provider IDs are opaque.
func ValidateResponse(r ResponseRequest) error {
	if !r.DelegationID.Valid() {
		return fmt.Errorf("delegation_id required: %w", apperr.ErrInvalid)
	}
	return nil
}

// CanContinue requires the same expert and an acknowledged provider task.
func (t Delegation) CanContinue(expertID string) bool {
	return t.ExpertID == expertID && t.ProviderID != ""
}
