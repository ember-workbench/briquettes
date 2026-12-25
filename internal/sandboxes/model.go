// Package sandboxes defines shared repository sandbox operations independently of their provider.
package sandboxes

import (
	"time"
)

// Status is the saved lifecycle state of a work item sandbox.
type Status string

const (
	// StatusPreparing means creation or repository cloning is in progress.
	StatusPreparing Status = "preparing"
	// StatusPrepared means repository preparation succeeded and access is available.
	StatusPrepared Status = "prepared"
	// StatusDeleting means closure is settling preparation or deleting the sandbox.
	StatusDeleting Status = "deleting"
	// StatusDeleted means the provider confirmed deletion or absence.
	StatusDeleted Status = "deleted"
	// StatusError means preparation, expiration, or deletion prevents use.
	StatusError Status = "error"
	// RuntimePreparing means the provider is creating the guest.
	RuntimePreparing = "preparing"
	// RuntimeReady means the provider instance is available, before repository preparation.
	RuntimeReady = "ready"
	// RuntimeFailed means the provider instance cannot be used.
	RuntimeFailed = "failed"
	// OperationPending prevents access before a lifecycle operation finishes.
	OperationPending = "pending"
	// CheckoutPath is the repository directory inside every prepared sandbox.
	CheckoutPath = "/data/workspace/repository"
	// WorkspacePath is the guest's initial working directory before cloning.
	WorkspacePath = "/data/workspace"
	// MaxErrorBytes bounds persisted failure descriptions.
	MaxErrorBytes = 4096
	// ProcessRunning identifies an active guest command.
	ProcessRunning = "running"
	// ProcessExited identifies a completed guest command.
	ProcessExited = "exited"
)

// CreateRequest freezes the template selection and idempotent creation identity.
type CreateRequest struct{ RequestID, Template string }

// ProviderID identifies a runtime allocated by the sandbox provider.
type ProviderID string

// RuntimeSandbox describes a provider instance without exposing protocol enums.
type RuntimeSandbox struct {
	ID               ProviderID
	State, Operation string
	ExpiresAt        time.Time
}

// RequestResponse reports preparation acceptance or a previously recorded outcome.
type RequestResponse struct {
	Status Status `json:"status"`
	Error  string `json:"error,omitempty"`
}

// Binding is an application-private association between a caller and a sandbox.
type Binding struct {
	SandboxID           ProviderID
	CheckoutPath, Error string
	Status              Status
	ExpiresAt           *time.Time
}

// StartRequest supplies an executable and arguments, not implicit shell text.
type StartRequest struct {
	Command []string          `json:"command"`
	CWD     string            `json:"cwd,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// Process reports a guest command's state; ExitCode is present only after exit.
type Process struct {
	ID       string `json:"process_id"`
	State    string `json:"state"`
	ExitCode *int32 `json:"exit_code,omitempty"`
}

// Snapshot reports the sandbox lifecycle and any live availability error.
type Snapshot struct {
	Status    Status     `json:"status"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Error     string     `json:"error,omitempty"`
}

// Summary reports the current lifecycle without exposing provider references.
// Error explains a failed preparation, expiration, or deletion; expiry bounds live access.
type Summary struct {
	Status    Status
	ExpiresAt *time.Time
	Error     string
}

// CleanupOutcome records the result of a provider deletion attempt.
type CleanupOutcome int

const (
	// DeletionConfirmed means the provider confirmed the sandbox is gone.
	DeletionConfirmed CleanupOutcome = iota + 1
	// IdentityMissing means the sandbox could not be addressed for deletion.
	IdentityMissing
	// DeletionUnconfirmed means the provider did not confirm deletion in time.
	DeletionUnconfirmed
)

// SettlePreparation suppresses late results after closure. Metadata is
// observed separately, before this event, so cleanup can retain a late identity.
func (s *Summary) SettlePreparation(failure string) bool {
	if s == nil || s.Status != StatusPreparing {
		return false
	}
	if failure == "" {
		s.Status = StatusPrepared
	} else {
		s.Status = StatusError
		s.Error = failure
	}
	return true
}

// ExpireReadiness reports whether the sandbox expired before the readiness notice.
func (s *Summary) ExpireReadiness(now time.Time) bool {
	if s != nil && s.ExpiresAt != nil && s.Status == StatusPrepared && !s.ExpiresAt.After(now) {
		s.Status = StatusError
		s.Error = "Sandbox expired before its readiness message could be delivered."
		return true
	}
	return false
}

// BeginCleanup closes admission and reports whether deletion is needed.
func (s *Summary) BeginCleanup() bool {
	if s == nil {
		return false
	}
	switch s.Status {
	case StatusPreparing, StatusPrepared, StatusError:
		s.Status = StatusDeleting
		s.Error = ""
		return true
	default:
		return false
	}
}

// SettleCleanup deliberately accepts empty and unknown incoming statuses.
// Only cleanup entry has a terminal-state guard; confirmed deletion preserves any
// error that begin-closure did not clear.
func (s *Summary) SettleCleanup(outcome CleanupOutcome) {
	var failure string
	switch outcome {
	case DeletionConfirmed:
		s.Status = StatusDeleted
		return
	case IdentityMissing:
		failure = "Sandbox creation returned no identity; deletion was not attempted. Recorded expiration still applies."
	case DeletionUnconfirmed:
		failure = "Sandbox deletion could not be confirmed within the cleanup policy. Recorded expiration still applies."
	default:
		return
	}
	s.Status = StatusError
	s.Error = failure
}

// BeginPreparation starts preparation once and preserves the outcome on retries.
func (s *Summary) BeginPreparation() bool {
	if s.Status != "" {
		return false
	}
	*s = Summary{Status: StatusPreparing}
	return true
}
