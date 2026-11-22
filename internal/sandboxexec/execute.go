// Package sandboxexec implements local-style file and command tools inside a shared sandbox.
// Filesystem semantics are adapted from kagent's Apache-2.0 local tools at a08cde76ad64.
package sandboxexec

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

const (
	// ToolPrefix distinguishes shared-sandbox operations from agent-local tools.
	ToolPrefix = "br_sandbox_"
	// ReadFile identifies a numbered text file read.
	ReadFile = "read_file"
	// WriteFile identifies a text file replacement.
	WriteFile = "write_file"
	// EditFile identifies an exact string edit.
	EditFile = "edit_file"
	// ListFiles identifies a directory listing.
	ListFiles = "list_files"
	// GrepFile identifies a regular-expression search.
	GrepFile = "grep_file"
	// Bash identifies a bounded shell invocation.
	Bash = "bash"
	// MaxTimeoutSeconds is the local bash tool's maximum execution time.
	MaxTimeoutSeconds = 600
	// DefaultTimeoutSeconds is the local bash tool's default execution time.
	DefaultTimeoutSeconds = 60
	// MaxRequestBytes bounds a private helper request, including JSON overhead.
	MaxRequestBytes = 2 << 20
	// MaxOutputBytes bounds captured human-readable operation output before markers.
	MaxOutputBytes = maxFileOutputBytes
	// BinaryPath is the packaged helper executable relative to Briquettes's working directory.
	BinaryPath = "bin/mr-sandbox-tools"
	// GuestBinaryPath is the installed helper outside the repository checkout.
	GuestBinaryPath = "/data/workspace/.briquettes/mr-sandbox-tools"
	// RequestPathPrefix selects private per-invocation input files in the sandbox.
	RequestPathPrefix = "/tmp/mr-sandbox-request-"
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

// Request carries one private operation to the guest helper. It is not an MCP response.
type Request struct {
	Workspace string          `json:"workspace"`
	Operation string          `json:"operation"`
	Input     json.RawMessage `json:"input"`
}

// Execute performs one operation and returns the local tool's readable result.
// Logical and filesystem failures are reported as Error-prefixed text, matching
// local tools. Bash owns and stops its descendants before returning.
func Execute(ctx context.Context, workspace, operation string, input json.RawMessage) string {
	result, err := execute(ctx, workspace, operation, input)
	if err != nil {
		return "Error: " + err.Error()
	}
	return result
}

func resolvePath(workspace, requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested == "" {
		return "", fmt.Errorf("no file path provided")
	}
	if filepath.IsAbs(requested) {
		return filepath.Clean(requested), nil
	}
	return filepath.Join(workspace, requested), nil
}

func execute(ctx context.Context, root, op string, raw json.RawMessage) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	switch op {
	case ReadFile:
		var r ReadRequest
		if err := json.Unmarshal(raw, &r); err != nil {
			return "", err
		}
		p, err := resolvePath(root, r.FilePath)
		if err != nil {
			return "", err
		}
		return readFileContent(ctx, p, r.Offset, r.Limit)
	case WriteFile:
		var r WriteRequest
		if err := json.Unmarshal(raw, &r); err != nil {
			return "", err
		}
		p, err := resolvePath(root, r.FilePath)
		if err != nil {
			return "", err
		}
		if err := writeFileContent(ctx, p, r.Content); err != nil {
			return "", err
		}
		return fmt.Sprintf("Successfully wrote file: %s", p), nil
	case EditFile:
		var r EditRequest
		if err := json.Unmarshal(raw, &r); err != nil {
			return "", err
		}
		p, err := resolvePath(root, r.FilePath)
		if err != nil {
			return "", err
		}
		if err := editFileContent(ctx, p, r.OldString, r.NewString, r.ReplaceAll); err != nil {
			return "", err
		}
		return fmt.Sprintf("Successfully edited file: %s", p), nil
	case ListFiles:
		var r ListRequest
		if err := json.Unmarshal(raw, &r); err != nil {
			return "", err
		}
		if strings.TrimSpace(r.Path) == "" {
			r.Path = "."
		}
		p, err := resolvePath(root, r.Path)
		if err != nil {
			return "", err
		}
		return listDirContent(ctx, p)
	case GrepFile:
		var r GrepRequest
		if err := json.Unmarshal(raw, &r); err != nil {
			return "", err
		}
		if strings.TrimSpace(r.Pattern) == "" {
			return "", fmt.Errorf("no pattern provided")
		}
		p, err := resolvePath(root, r.Path)
		if err != nil {
			return "", err
		}
		return grepContent(ctx, p, r.Pattern, r.Recursive, r.IgnoreCase)
	case Bash:
		var r BashRequest
		if err := json.Unmarshal(raw, &r); err != nil {
			return "", err
		}
		if strings.TrimSpace(r.Command) == "" {
			return "", fmt.Errorf("no command provided")
		}
		if r.TimeoutSeconds < 0 || r.TimeoutSeconds > MaxTimeoutSeconds {
			return "", fmt.Errorf("timeout_seconds must be between 0 and %d (0 uses the %d-second default)", MaxTimeoutSeconds, DefaultTimeoutSeconds)
		}
		timeout := time.Duration(r.TimeoutSeconds) * time.Second
		out, err := executeCommand(ctx, strings.TrimSpace(r.Command), commandConfig{directory: root, timeout: timeout})
		if err != nil {
			return "", fmt.Errorf("%w\n%s", err, out)
		}
		return out, nil
	default:
		return "", fmt.Errorf("unknown operation %q", op)
	}
}
