package agentconfig

import (
	"fmt"
	"slices"
	"strings"
)

const (
	ClaudeToolsDefault          = "default"
	ClaudePermissionBypass      = "bypassPermissions"
	ClaudePermissionDontAsk     = "dontAsk"
	ClaudePermissionAcceptEdits = "acceptEdits"
	ClaudePermissionAuto        = "auto"
	ClaudePermissionManual      = "manual"
	ClaudePermissionPlan        = "plan"
	CodexApprovalNever          = "never"
	CodexApprovalOnRequest      = "on-request"
	CodexApprovalUntrusted      = "untrusted"
	CodexSandboxFullAccess      = "danger-full-access"
	CodexSandboxReadOnly        = "read-only"
	CodexSandboxWorkspaceWrite  = "workspace-write"
)

// ClaudeOptions controls native tool availability and execution permissions.
// A nil Tools slice uses the native default set; an empty slice disables tools.
type ClaudeOptions struct {
	Tools          []string `json:"tools"`
	PermissionMode string   `json:"permission_mode,omitempty"`
}

// CodexOptions controls approvals, filesystem isolation and native delegation.
// MultiAgent is a pointer so an explicit false survives default resolution.
type CodexOptions struct {
	ApprovalPolicy string `json:"approval_policy,omitempty"`
	SandboxMode    string `json:"sandbox_mode,omitempty"`
	MultiAgent     *bool  `json:"multi_agent,omitempty"`
}

func (options *ClaudeOptions) WithDefaults() ClaudeOptions {
	result := ClaudeOptions{Tools: []string{ClaudeToolsDefault}, PermissionMode: ClaudePermissionBypass}
	if options != nil {
		if options.Tools != nil {
			result.Tools = slices.Clone(options.Tools)
		}
		if options.PermissionMode != "" {
			result.PermissionMode = options.PermissionMode
		}
	}
	return result
}

func (options *CodexOptions) WithDefaults() CodexOptions {
	enabled := true
	result := CodexOptions{ApprovalPolicy: CodexApprovalNever, SandboxMode: CodexSandboxFullAccess, MultiAgent: &enabled}
	if options != nil {
		if options.ApprovalPolicy != "" {
			result.ApprovalPolicy = options.ApprovalPolicy
		}
		if options.SandboxMode != "" {
			result.SandboxMode = options.SandboxMode
		}
		if options.MultiAgent != nil {
			enabled = *options.MultiAgent
		}
	}
	return result
}

func (options ClaudeOptions) Validate() error {
	switch options.PermissionMode {
	case ClaudePermissionBypass, ClaudePermissionDontAsk, ClaudePermissionAcceptEdits, ClaudePermissionAuto, ClaudePermissionManual, ClaudePermissionPlan:
	default:
		return fmt.Errorf("unsupported Claude permission mode %q", options.PermissionMode)
	}
	seen := map[string]bool{}
	for _, tool := range options.Tools {
		if err := ValidateName(tool); err != nil {
			return fmt.Errorf("Claude built-in tool: %w", err)
		}
		if strings.HasPrefix(tool, "-") {
			return fmt.Errorf("invalid Claude built-in tool %q", tool)
		}
		if seen[tool] {
			return fmt.Errorf("duplicate Claude built-in tool %q", tool)
		}
		if tool == ClaudeToolsDefault && len(options.Tools) != 1 {
			return fmt.Errorf("Claude default tools cannot be combined with named tools")
		}
		seen[tool] = true
	}
	return nil
}

func (options CodexOptions) Validate() error {
	switch options.ApprovalPolicy {
	case CodexApprovalNever, CodexApprovalOnRequest, CodexApprovalUntrusted:
	default:
		return fmt.Errorf("unsupported Codex approval policy %q", options.ApprovalPolicy)
	}
	switch options.SandboxMode {
	case CodexSandboxFullAccess, CodexSandboxReadOnly, CodexSandboxWorkspaceWrite:
	default:
		return fmt.Errorf("unsupported Codex sandbox mode %q", options.SandboxMode)
	}
	return nil
}

func validateExecution(harness string, claude *ClaudeOptions, codex *CodexOptions) error {
	if claude != nil && harness != HarnessClaude {
		return fmt.Errorf("Claude execution settings require the Claude harness")
	}
	if codex != nil && harness != HarnessCodex {
		return fmt.Errorf("Codex execution settings require the Codex harness")
	}
	if harness == HarnessClaude {
		return claude.WithDefaults().Validate()
	}
	if harness == HarnessCodex {
		return codex.WithDefaults().Validate()
	}
	return nil
}
