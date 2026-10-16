// Package harness adapts existing coding CLIs. It does not implement a model
// loop: Codex or Claude owns tool calling, command execution, and model context.
package harness

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"example.com/software-factory/internal/factory"
	"example.com/software-factory/internal/process"
)

type Config struct {
	Backend         string
	Model           string
	BaseURL         string
	APIKey          string
	KeyVariable     string
	ExternalSandbox bool
	Timeout         time.Duration
}

// Request describes one fresh harness invocation. No conversation is resumed
// after a worker crash; the activity retries from the last completed candidate.
type Request struct {
	Prompt  string
	Repo    string
	LogPath string
	Round   int
}

type Briquettes struct {
	config Config
}

func New(config Config) (*Briquettes, error) {
	switch config.Backend {
	case "codex", "claude", "mock":
	default:
		return nil, fmt.Errorf("unsupported harness backend %q", config.Backend)
	}
	return &Briquettes{config: config}, nil
}

func (briquettes *Briquettes) Code(ctx context.Context, request Request) (string, error) {
	return briquettes.run(ctx, request, false)
}

func (briquettes *Briquettes) Review(ctx context.Context, request Request) (factory.Review, error) {
	answer, err := briquettes.run(ctx, request, true)
	if err != nil {
		return factory.Review{}, err
	}
	return parseReview(answer)
}

func (briquettes *Briquettes) run(ctx context.Context, request Request, reviewing bool) (string, error) {
	if briquettes.config.Backend == "mock" {
		return runMock(request, reviewing)
	}
	if briquettes.config.APIKey == "" {
		return "", fmt.Errorf("set %s for the %s backend", briquettes.config.KeyVariable, briquettes.config.Backend)
	}

	ctx, cancel := context.WithTimeout(ctx, briquettes.config.Timeout)
	defer cancel()

	scratch, err := os.MkdirTemp("", "factory-harness-")
	if err != nil {
		return "", fmt.Errorf("create harness scratch directory: %w", err)
	}
	defer os.RemoveAll(scratch)

	if briquettes.config.Backend == "claude" {
		return briquettes.runClaude(ctx, request, reviewing)
	}
	return briquettes.runCodex(ctx, request, scratch, reviewing)
}

func (briquettes *Briquettes) execute(ctx context.Context, request Request, name string, args []string) error {
	log, err := os.Create(request.LogPath)
	if err != nil {
		return fmt.Errorf("create harness log: %w", err)
	}
	defer log.Close()

	err = process.Run(ctx, process.Command{
		Name:   name,
		Args:   args,
		Dir:    request.Repo,
		Input:  request.Prompt,
		Output: log,
	})
	if err != nil {
		return fmt.Errorf("%s failed: %w; log: %s\n%s", name, err, request.LogPath, briquettes.logTail(request.LogPath))
	}
	return nil
}

func (briquettes *Briquettes) logTail(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	text := string(data)
	if len(text) > 3000 {
		text = text[len(text)-3000:]
	}
	if briquettes.config.APIKey != "" {
		text = strings.ReplaceAll(text, briquettes.config.APIKey, "[redacted]")
	}
	return text
}
