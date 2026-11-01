package config

import (
	"fmt"
	"slices"
	"strings"
)

const (
	// ClaudeToolsDefault selects the native default Claude built-in tool set.
	ClaudeToolsDefault = "default"
	// ClaudePermissionBypass selects the Claude bypass permission mode.
	ClaudePermissionBypass = "bypassPermissions"
	// ClaudePermissionDontAsk selects the Claude dont ask permission mode.
	ClaudePermissionDontAsk = "dontAsk"
	// ClaudePermissionAcceptEdits selects the Claude accept edits permission mode.
	ClaudePermissionAcceptEdits = "acceptEdits"
	// ClaudePermissionAuto selects the Claude auto permission mode.
	ClaudePermissionAuto = "auto"
	// ClaudePermissionManual selects the Claude manual permission mode.
	ClaudePermissionManual = "manual"
	// ClaudePermissionPlan selects the Claude plan permission mode.
	ClaudePermissionPlan = "plan"
	// CodexApprovalNever selects the Codex never approval policy.
	CodexApprovalNever = "never"
	// CodexApprovalOnRequest selects the Codex on request approval policy.
	CodexApprovalOnRequest = "on-request"
	// CodexApprovalUntrusted selects the Codex untrusted approval policy.
	CodexApprovalUntrusted = "untrusted"
	// CodexSandboxFullAccess selects the Codex full access filesystem sandbox mode.
	CodexSandboxFullAccess = "danger-full-access"
	// CodexSandboxReadOnly selects the Codex read only filesystem sandbox mode.
	CodexSandboxReadOnly = "read-only"
	// CodexSandboxWorkspaceWrite selects the Codex workspace write filesystem sandbox mode.
	CodexSandboxWorkspaceWrite = "workspace-write"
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

// WithDefaults returns detached native execution settings with omitted options filled.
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

// WithDefaults returns detached native execution settings with omitted options filled.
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

// Validate rejects unsupported native execution policy values.
func (options ClaudeOptions) Validate() error {
	switch options.PermissionMode {
	case ClaudePermissionBypass, ClaudePermissionDontAsk, ClaudePermissionAcceptEdits, ClaudePermissionAuto, ClaudePermissionManual, ClaudePermissionPlan:
	default:
		return fmt.Errorf("unsupported Claude permission mode %q", options.PermissionMode)
	}
	seen := map[string]bool{}
	for _, tool := range options.Tools {
		if err := ValidateName(tool); err != nil {
			return fmt.Errorf("claude built-in tool: %w", err)
		}
		if strings.HasPrefix(tool, "-") {
			return fmt.Errorf("invalid Claude built-in tool %q", tool)
		}
		if seen[tool] {
			return fmt.Errorf("duplicate Claude built-in tool %q", tool)
		}
		if tool == ClaudeToolsDefault && len(options.Tools) != 1 {
			return fmt.Errorf("claude default tools cannot be combined with named tools")
		}
		seen[tool] = true
	}
	return nil
}

// Validate rejects unsupported native execution policy values.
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
		return fmt.Errorf("claude execution settings require the Claude harness")
	}
	if codex != nil && harness != HarnessCodex {
		return fmt.Errorf("codex execution settings require the Codex harness")
	}
	if harness == HarnessClaude {
		return claude.WithDefaults().Validate()
	}
	if harness == HarnessCodex {
		return codex.WithDefaults().Validate()
	}
	return nil
}
