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
	// MaxToolBytes bounds decoded file writes and combined process output.
	MaxToolBytes = 1 << 20
	// MaxPageBytes bounds one numbered text page.
	MaxPageBytes = 32 << 10
	// MaxPageLines bounds the number of text lines in one read.
	MaxPageLines = 2000
	// MaxLineBytes bounds one returned text line before truncation.
	MaxLineBytes = 2000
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

// ProcessRequest selects a process in the caller's resolved sandbox.
type ProcessRequest struct {
	ProcessID string `json:"process_id"`
}

// OutputRequest selects available output with continuation byte offsets.
type OutputRequest struct {
	ProcessID    string `json:"process_id"`
	StdoutOffset int64  `json:"stdout_offset,omitempty"`
	StderrOffset int64  `json:"stderr_offset,omitempty"`
}

// Outputs returns bounded base64 output and the next byte offsets to read.
type Outputs struct {
	StdoutBase64 string `json:"stdout_base64"`
	StderrBase64 string `json:"stderr_base64"`
	StdoutOffset int64  `json:"stdout_offset"`
	StderrOffset int64  `json:"stderr_offset"`
	Truncated    bool   `json:"truncated"`
}

// ReadRequest selects a text file and optional one-based line range.
type ReadRequest struct {
	Path   string `json:"path"`
	Offset int    `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

// FilePage contains numbered text and a continuation offset when more exists.
type FilePage struct {
	Text       string `json:"text"`
	NextOffset int    `json:"next_offset,omitempty"`
}

// WriteRequest replaces a whole file with decoded base64 bytes.
type WriteRequest struct {
	Path       string `json:"path"`
	DataBase64 string `json:"data_base64"`
	Mode       uint32 `json:"mode,omitempty"`
}

// Written reports the number of acknowledged file bytes.
type Written struct {
	BytesWritten int64 `json:"bytes_written"`
}

// Snapshot reports preparation or live expiration to an assigned expert.
type Snapshot struct {
	Status    string     `json:"status"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Error     string     `json:"error,omitempty"`
}
