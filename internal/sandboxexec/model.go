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
	// Bash identifies a bounded shell invocation.
	Bash = "bash"
	// MaxTimeoutSeconds bounds one shell invocation.
	MaxTimeoutSeconds = 600
	// DefaultTimeoutSeconds is the default shell execution time.
	DefaultTimeoutSeconds = 60
	// MaxRequestBytes bounds one tool request.
	MaxRequestBytes = 2 << 20
	// MaxOutputBytes bounds captured readable output before truncation markers.
	MaxOutputBytes = 64 << 10
	// MaxEditFileBytes bounds existing files and edit results.
	MaxEditFileBytes = 64 << 20
	// DefaultReadLines bounds the default source-file page.
	DefaultReadLines = 2000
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

// BashRequest runs a fresh shell in the checkout with a bounded lifetime.
type BashRequest struct {
	Command        string `json:"command"`
	Description    string `json:"description,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
}
