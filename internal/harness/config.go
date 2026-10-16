package harness

import (
	"fmt"
	"os"
	"strconv"
)

// LoadConfig reads only harness settings. API and orchestrator do not use it.
func LoadConfig() (Config, error) {
	externalSandbox, err := strconv.ParseBool(env("CODEX_EXTERNAL_SANDBOX", "false"))
	if err != nil {
		return Config{}, fmt.Errorf("CODEX_EXTERNAL_SANDBOX must be true or false")
	}

	backend := env("AGENT_BACKEND", "codex")
	keyName, baseURL := "CODEX_API_KEY", os.Getenv("OPENAI_BASE_URL")
	if backend == "claude" {
		keyName, baseURL = "ANTHROPIC_API_KEY", os.Getenv("ANTHROPIC_BASE_URL")
	}

	return Config{
		Backend:         backend,
		Model:           os.Getenv("AGENT_MODEL"),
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
