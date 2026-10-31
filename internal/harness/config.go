package harness

import (
	"fmt"
	"os"
)

// Harness configuration keys are shared by loading and worker/session setup.
const (
	BackendCodex       = "codex"
	BackendClaude      = "claude"
	BackendMock        = "mock"
	EnvBackend         = "AGENT_BACKEND"
	EnvCodexVersion    = "CODEX_VERSION"
	EnvClaudeVersion   = "CLAUDE_VERSION"
	EnvClaudeAPIKey    = "ANTHROPIC_API_KEY"
	EnvClaudeAuthToken = "ANTHROPIC_AUTH_TOKEN"
	EnvClaudeBaseURL   = "ANTHROPIC_BASE_URL"
	EnvPassEnv         = "AGENT_PASS_ENV"
	EnvCommand         = "AGENT_COMMAND"
)

// LoadConfig reads the deployment's explicit mock substitution. Native settings
// come from each activity's frozen agent/harness configuration.
func LoadConfig() (Config, error) {
	backend := os.Getenv(EnvBackend)
	if backend != "" && backend != BackendMock {
		return Config{}, fmt.Errorf("%s supports only mock substitution; native harnesses are selected by agents", EnvBackend)
	}
	return Config{Backend: backend}, nil
}
