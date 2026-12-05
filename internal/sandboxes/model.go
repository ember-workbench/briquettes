// Package sandboxes defines shared repository sandbox operations independently of their provider.
package sandboxes

import "time"

const (
	// StatusPreparing means creation or repository cloning is in progress.
	StatusPreparing = "preparing"
	// StatusPrepared means repository preparation succeeded and access is available.
	StatusPrepared = "prepared"
	// StatusDeleting means closure is settling preparation or deleting the sandbox.
	StatusDeleting = "deleting"
	// StatusDeleted means the provider confirmed deletion or absence.
	StatusDeleted = "deleted"
	// StatusError means preparation, expiration, or deletion prevents use.
	StatusError = "error"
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
type CreateRequest struct{ RequestID, Namespace, Template string }

// RuntimeSandbox describes a provider instance without exposing protocol enums.
type RuntimeSandbox struct {
	ID, State, Operation string
	ExpiresAt            time.Time
}

// RequestResponse reports preparation acceptance or a previously recorded outcome.
type RequestResponse struct {
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

// Binding is an application-private association between a caller and a sandbox.
type Binding struct {
	SandboxID, CheckoutPath, Status, Error string
	ExpiresAt                              *time.Time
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
	Status    string     `json:"status"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Error     string     `json:"error,omitempty"`
}
