// Package sandboxes defines shared repository sandbox operations independently of their provider.
package sandboxes

import "time"

const (
	// StatusPreparing means creation or repository cloning is in progress.
	StatusPreparing = "preparing"
	// StatusReady means repository preparation succeeded.
	StatusReady = "ready"
	// StatusFailed means preparation or the runtime cannot be used.
	StatusFailed = "failed"
	// StatusExpired means the sandbox's lifetime has elapsed.
	StatusExpired = "expired"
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

// Snapshot reports preparation or live expiration to an assigned expert.
type Snapshot struct {
	Status    string     `json:"status"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Error     string     `json:"error,omitempty"`
}
