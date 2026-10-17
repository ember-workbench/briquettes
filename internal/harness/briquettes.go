// Package harness adapts existing coding CLIs. It does not implement a model
// loop: Codex or Claude owns tool calling, command execution, and model context.
package harness

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"example.com/software-factory/internal/contracts"
)

type Config struct {
	Backend         string
	Model           string
	BaseURL         string
	APIKey          string
	KeyVariable     string
	ExternalSandbox bool
	Command         string
	NativeConfigDir string
	PassEnv         []string
	ReadOnly        bool
}

// Request describes one fresh harness invocation. No conversation is resumed
// after a worker crash; the activity retries from the last completed candidate.
type Request struct {
	Prompt         string
	Repo           string
	LogPath        string
	Round          int
	SessionDir     string
	ResultSchema   []byte
	ResultContract string
	ReadOnly       bool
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

// Run starts a new conversation while leaving the caller's repository intact.
// The temporary home contains approved native configuration, never old sessions.
func (briquettes *Briquettes) Run(ctx context.Context, request Request) (string, error) {
	var err error
	if request.SessionDir == "" {
		request.SessionDir, err = os.MkdirTemp("", "factory-session-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(request.SessionDir)
	}
	if err := briquettes.prepareSession(request.SessionDir); err != nil {
		return "", err
	}
	return briquettes.run(ctx, request, request.ReadOnly || briquettes.config.ReadOnly)
}

func (briquettes *Briquettes) Review(ctx context.Context, request Request) (contracts.Review, error) {
	if len(request.ResultSchema) == 0 {
		request.ResultSchema = reviewSchema
	}
	answer, err := briquettes.run(ctx, request, true)
	if err != nil {
		return contracts.Review{}, err
	}
	return parseReview(answer)
}

func (briquettes *Briquettes) run(ctx context.Context, request Request, reviewing bool) (string, error) {
	if briquettes.config.Backend == "mock" {
		if request.ResultContract != "" {
			return runStructuredMock(request)
		}
		return runMock(request, reviewing)
	}
	if briquettes.config.APIKey == "" {
		return "", fmt.Errorf("set %s for the %s backend", briquettes.config.KeyVariable, briquettes.config.Backend)
	}

	if briquettes.config.Backend == "claude" {
		return briquettes.runClaude(ctx, request, reviewing)
	}
	return briquettes.runCodex(ctx, request, reviewing)
}

func (briquettes *Briquettes) execute(ctx context.Context, request Request, name string, args []string) error {
	log, err := os.Create(request.LogPath)
	if err != nil {
		return fmt.Errorf("create harness log: %w", err)
	}
	defer log.Close()

	// CommandContext uses the activity's context and deadline. The Go worker
	// starts the harness; Codex/Claude still owns all model/tool execution.
	command := exec.CommandContext(ctx, name, args...)
	if briquettes.config.Command != "" {
		command = exec.CommandContext(ctx, briquettes.config.Command, args...)
	}
	command.Dir = request.Repo
	command.Stdin = strings.NewReader(request.Prompt)
	command.Stdout = log
	command.Stderr = log
	if request.SessionDir != "" {
		command.Env = briquettes.sessionEnvironment(request.SessionDir)
	}
	if err := runProcess(ctx, command); err != nil {
		return fmt.Errorf("%s failed: %w; log: %s", name, err, request.LogPath)
	}
	return nil
}
