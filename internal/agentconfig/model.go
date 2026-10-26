// Package agentconfig defines harness-independent invocation settings. Native
// configuration files and CLI arguments belong to harness adapters.
package agentconfig

const (
	HarnessCodex  = "codex"
	HarnessClaude = "claude"
	HarnessMock   = "mock"
	EffortNone    = "none"
	EffortMinimal = "minimal"
	EffortLow     = "low"
	EffortMedium  = "medium"
	EffortHigh    = "high"
	EffortXHigh   = "xhigh"
)

// Settings permits step overrides. A nil Tools map inherits defaults; an empty
// map explicitly disables MCP. Do not omit Tools when serializing this type.
type Settings struct {
	Model           string              `json:"model,omitempty"`
	ReasoningEffort string              `json:"reasoning_effort,omitempty"`
	Tools           map[string][]string `json:"tools"`
}

type Worker struct {
	Settings
	Harness  string         `json:"harness"`
	Provider string         `json:"provider"`
	Claude   *ClaudeOptions `json:"claude,omitempty"`
	Codex    *CodexOptions  `json:"codex,omitempty"`
}

type Provider struct {
	URL       string `json:"url"`
	APIKeyEnv string `json:"api_key_env"`
}

type MCPServer struct {
	URL            string   `json:"url"`
	BearerTokenEnv string   `json:"bearer_token_env,omitempty"`
	Tools          []string `json:"tools"`
}

// Runtime is the resolved, immutable configuration passed across Temporal.
// Environment references carry names only, never credential values.
type Runtime struct {
	Harness         string               `json:"harness"`
	Model           string               `json:"model"`
	ReasoningEffort string               `json:"reasoning_effort,omitempty"`
	Provider        Provider             `json:"provider"`
	MCPServers      map[string]MCPServer `json:"mcp_servers"`
	Claude          *ClaudeOptions       `json:"claude,omitempty"`
	Codex           *CodexOptions        `json:"codex,omitempty"`
}
