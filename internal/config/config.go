// Package config reads process configuration once, at startup.
package config

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"example.com/software-factory/internal/harness"
)

type Config struct {
	Role            string
	TemporalAddress string
	ListenAddress   string
	PublicURL       string
	DataDir         string
	ReviewDir       string
	ProjectDir      string
	Harness         harness.Config
}

func Load() (Config, error) {
	timeout, err := strconv.Atoi(env("AGENT_TIMEOUT_SECONDS", "600"))
	if err != nil || timeout <= 0 {
		return Config{}, fmt.Errorf("AGENT_TIMEOUT_SECONDS must be a positive integer")
	}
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
		Role:            os.Getenv("WORKER_ROLE"),
		TemporalAddress: env("TEMPORAL_ADDRESS", "localhost:7233"),
		ListenAddress:   ":8000",
		PublicURL:       env("PUBLIC_URL", "http://localhost:8000"),
		DataDir:         "/data/jobs",
		ReviewDir:       "/reviews",
		ProjectDir:      "/opt/factory/demo",
		Harness: harness.Config{
			Backend:         backend,
			Model:           os.Getenv("AGENT_MODEL"),
			BaseURL:         baseURL,
			APIKey:          os.Getenv(keyName),
			KeyVariable:     keyName,
			ExternalSandbox: externalSandbox,
			Timeout:         time.Duration(timeout) * time.Second,
		},
	}, nil
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
