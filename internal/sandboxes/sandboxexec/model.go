// Package sandboxexec defines the agent-facing sandbox file/shell contracts.
// Briquettes implements them through kagent file and process primitives.
package sandboxexec

const (
	// ToolPrefix distinguishes shared-sandbox tools from agent-local tools.
	ToolPrefix = "br_sandbox_"
	// ReadFile identifies a numbered text-file read.
	ReadFile = "read_file"
	// WriteFile identifies a text-file replacement.
	WriteFile = "write_file"
	// EditFile identifies an exact string edit.
	EditFile = "edit_file"
	// ListFiles identifies a directory listing.
	ListFiles = "list_files"
	// GrepFile identifies a regular-expression search.
	GrepFile = "grep_file"
	// Bash starts a shell invocation with a bounded observation wait.
	Bash = "bash"
	// ReadCommand observes a previously started command without restarting it.
	ReadCommand = "read_command"
	// CancelCommand terminates a recorded command's process group.
	CancelCommand = "cancel_command"
	// CommandWaitSeconds bounds observation below the harness's MCP deadline.
	CommandWaitSeconds = 270
	// CommandRunning means the native command has not exited.
	CommandRunning = "running"
	// CommandExited means the native exit code is available.
	CommandExited = "exited"
	// CommandUnknown means the guest no longer retains authoritative state.
	CommandUnknown = "unknown"
	// DefaultTimeoutSeconds bounds file utility and file-transfer operations.
	DefaultTimeoutSeconds = 60
	// MaxRequestBytes bounds one tool request.
	MaxRequestBytes = 2 << 20
	// MaxOutputBytes bounds captured readable output before truncation markers.
	MaxOutputBytes = 64 << 10
	// MaxEditFileBytes bounds existing files and edit results.
	MaxEditFileBytes = 64 << 20
	// DefaultReadLines bounds the default source-file page.
	DefaultReadLines = 2000
	// MaxReadPageBytes bounds one numbered source-file page and its continuation.
	MaxReadPageBytes = 32 << 10
	// MaxLineRunes bounds the displayed portion of one source line.
	MaxLineRunes = 2000
	// MaxLineBytes bounds the scanner buffer for source-file reads.
	MaxLineBytes = 1 << 20
)

// ReadRequest selects a file and a one-based line range.
type ReadRequest struct {
	FilePath string `json:"file_path"`
	Offset   int    `json:"offset,omitempty"`
	Limit    int    `json:"limit,omitempty"`
}

// WriteRequest replaces a file with text, creating parent directories as needed.
type WriteRequest struct {
	FilePath string `json:"file_path"`
	Content  string `json:"content"`
}

// EditRequest replaces a unique exact string unless ReplaceAll is requested.
type EditRequest struct {
	FilePath   string `json:"file_path"`
	OldString  string `json:"old_string"`
	NewString  string `json:"new_string"`
	ReplaceAll bool   `json:"replace_all,omitempty"`
}

// ListRequest selects a directory; an empty path selects the checkout.
type ListRequest struct {
	Path string `json:"path,omitempty"`
}

// GrepRequest searches a file or, when Recursive is true, a directory tree.
type GrepRequest struct {
	Pattern    string `json:"pattern"`
	Path       string `json:"path"`
	Recursive  bool   `json:"recursive,omitempty"`
	IgnoreCase bool   `json:"ignore_case,omitempty"`
}

// BashRequest starts a fresh shell, returning a handle after a bounded wait.
// Execution inherits the guest's process timeout independently of this wait.
type BashRequest struct {
	Command     string `json:"command"`
	Description string `json:"description,omitempty"`
	WaitSeconds *int   `json:"wait_seconds,omitempty"`
}

// CommandRequest identifies a command in the caller's assigned sandbox.
type CommandRequest struct {
	Handle string `json:"handle"`
}

// ReadCommandRequest resumes output at byte offsets returned by an earlier read.
// Omitted WaitSeconds waits briefly; zero returns currently available output.
type ReadCommandRequest struct {
	Handle       string `json:"handle"`
	StdoutOffset int64  `json:"stdout_offset,omitempty"`
	StderrOffset int64  `json:"stderr_offset,omitempty"`
	WaitSeconds  *int   `json:"wait_seconds,omitempty"`
}

// CommandResult contains resumable output and an authoritative observed status.
// Unknown status means the guest no longer retains the process; it is not success.
type CommandResult struct {
	Handle       string `json:"handle"`
	Status       string `json:"status"`
	ExitCode     *int32 `json:"exit_code,omitempty"`
	Output       string `json:"output,omitempty"`
	StdoutOffset int64  `json:"stdout_offset"`
	StderrOffset int64  `json:"stderr_offset"`
	MoreOutput   bool   `json:"more_output"`
}
