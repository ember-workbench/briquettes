// Package config defines harness-independent invocation settings. Native
// configuration files and CLI arguments belong to harness adapters.
package config

import "encoding/json"

const (
	// HarnessCodex selects the codex native agent backend.
	HarnessCodex = "codex"
	// HarnessClaude selects the claude native agent backend.
	HarnessClaude = "claude"
	// HarnessMock selects the mock native agent backend.
	HarnessMock = "mock"
	// EffortNone selects none reasoning effort.
	EffortNone = "none"
	// EffortMinimal selects minimal reasoning effort.
	EffortMinimal = "minimal"
	// EffortLow selects low reasoning effort.
	EffortLow = "low"
	// EffortMedium selects medium reasoning effort.
	EffortMedium = "medium"
	// EffortHigh selects high reasoning effort.
	EffortHigh = "high"
	// EffortXHigh selects x high reasoning effort.
	EffortXHigh = "xhigh"
)

// Settings permits step overrides. A nil Tools map inherits defaults; an empty
// map explicitly disables MCP. Do not omit Tools when serializing this type.
type Settings struct {
	Model           string              `json:"model,omitempty"`
	ReasoningEffort string              `json:"reasoning_effort,omitempty"`
	Tools           map[string][]string `json:"tools"`
}

// Harness is a reusable native adapter configuration and tool selection.
type Harness struct {
	Type     string              `json:"type"`
	Settings json.RawMessage     `json:"settings,omitempty"`
	Tools    map[string][]string `json:"tools,omitempty"`
}

// Agent composes a harness with model configuration and reusable instructions.
type Agent struct {
	Harness         string `json:"harness"`
	Provider        string `json:"provider"`
	Model           string `json:"model"`
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	Instructions    string `json:"instructions,omitempty"`
}

// Provider declares a model endpoint and its deployment-owned credential reference.
type Provider struct {
	URL       string `json:"url"`
	APIKeyEnv string `json:"api_key_env"`
}

// MCPServer declares a tool-server endpoint and its deployment-owned credential reference.
type MCPServer struct {
	URL            string   `json:"url"`
	BearerTokenEnv string   `json:"bearer_token_env,omitempty"`
	Tools          []string `json:"tools"`
}

// Runtime is the resolved, immutable configuration passed across Temporal.
// Environment references carry names only, never credential values.
type Runtime struct {
	HarnessName     string               `json:"harness_name,omitempty"`
	Instructions    string               `json:"instructions,omitempty"`
	Harness         string               `json:"harness"`
	Model           string               `json:"model"`
	ReasoningEffort string               `json:"reasoning_effort,omitempty"`
	Provider        Provider             `json:"provider"`
	MCPServers      map[string]MCPServer `json:"mcp_servers"`
	Claude          *ClaudeOptions       `json:"claude,omitempty"`
	Codex           *CodexOptions        `json:"codex,omitempty"`
}
