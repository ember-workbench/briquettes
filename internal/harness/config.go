package harness

import (
	"fmt"
	"os"
	"strconv"
)

// Harness configuration keys are shared by loading and worker/session setup.
const (
	BackendCodex             = "codex"
	BackendClaude            = "claude"
	BackendMock              = "mock"
	DefaultBackend           = BackendCodex
	DefaultExternalSandbox   = false
	EnvBackend               = "AGENT_BACKEND"
	EnvModel                 = "AGENT_MODEL"
	EnvCodexVersion          = "CODEX_VERSION"
	EnvExternalSandbox       = "CODEX_EXTERNAL_SANDBOX"
	EnvCodexAPIKey           = "CODEX_API_KEY"
	EnvCodexBaseURL          = "OPENAI_BASE_URL"
	EnvClaudeAPIKey          = "ANTHROPIC_API_KEY"
	EnvClaudeBaseURL         = "ANTHROPIC_BASE_URL"
	EnvNativeConfigDirectory = "AGENT_NATIVE_CONFIG_DIR"
	EnvPassEnv               = "AGENT_PASS_ENV"
	EnvCommand               = "AGENT_COMMAND"
)

// LoadConfig reads only harness settings. API and orchestrator do not use it.
func LoadConfig() (Config, error) {
	externalSandbox, err := strconv.ParseBool(env(EnvExternalSandbox, strconv.FormatBool(DefaultExternalSandbox)))
	if err != nil {
		return Config{}, fmt.Errorf("%s must be true or false", EnvExternalSandbox)
	}

	backend := env(EnvBackend, DefaultBackend)
	keyName, baseURL := EnvCodexAPIKey, os.Getenv(EnvCodexBaseURL)
	if backend == BackendClaude {
		keyName, baseURL = EnvClaudeAPIKey, os.Getenv(EnvClaudeBaseURL)
	}

	return Config{
		Backend:         backend,
		Model:           os.Getenv(EnvModel),
		CLIVersion:      os.Getenv(EnvCodexVersion),
		BaseURL:         baseURL,
		APIKey:          os.Getenv(keyName),
		KeyVariable:     keyName,
		ExternalSandbox: externalSandbox,
	}, nil
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
