// Package harness adapts existing coding CLIs. It does not implement a model
// loop: Codex or Claude owns tool calling, command execution, and model context.
package harness

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
	"github.com/ember-workbench/briquettes/pkg/process"
)

const sessionTempPattern = "factory-session-"

// Config selects the native CLI and its process environment defaults.
type Config struct {
	MockResponse      func(Request) (string, error)
	Backend           string
	Model             string
	CLIVersion        string
	BaseURL           string
	APIKey            string
	KeyVariable       string
	ExternalSandbox   bool
	Command           string
	NativeConfigDir   string
	PassEnv           []string
	ReadOnly          bool
	runtimeConfigured bool
}

// Request describes one fresh harness invocation. No conversation is resumed
// after a worker crash; the activity retries with the existing workspace files.
// Repo may survive retries; SessionDir must start empty and must not be resumed.
type Request struct {
	Runtime        *agentconfig.Runtime
	Prompt         string
	Repo           string
	Stdout, Stderr io.Writer
	SessionDir     string
	ResultSchema   []byte
	ReadOnly       bool
	Observer       Observer
}

// Observer receives original stream bytes before the final process outcome.
// Its implementation owns telemetry failures; they must not retry model work.
type Observer interface {
	Output(stream string, data []byte)
	ProcessExited(code *int, err error)
	CaptureError(err error)
}

// Briquettes adapts a configured native CLI. Temporal scheduling, workspace locking,
// result validation, and commit recovery remain with the caller.
type Briquettes struct {
	config Config
}

// New validates the selected backend and constructs a native harness briquettes.
func New(config Config) (*Briquettes, error) {
	if config.Backend == BackendMock && config.MockResponse == nil {
		return nil, fmt.Errorf("mock responder is not configured")
	}
	switch config.Backend {
	case BackendCodex, BackendClaude, BackendMock:
	default:
		return nil, fmt.Errorf("unsupported harness backend %q", config.Backend)
	}
	return &Briquettes{config: config}, nil
}

// Run starts a new conversation while leaving the caller's repository intact.
// The temporary home contains approved native configuration, never old sessions.
func (briquettes *Briquettes) Run(ctx context.Context, request Request) (string, error) {
	var err error
	if request.Runtime != nil {
		briquettes, err = briquettes.configuredBriquettes(request.Runtime)
		if err != nil {
			return "", err
		}
	}
	if request.SessionDir == "" {
		request.SessionDir, err = os.MkdirTemp("", sessionTempPattern)
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(request.SessionDir)
	}
	if err := briquettes.prepareSession(request.SessionDir); err != nil {
		return "", err
	}
	if request.Runtime != nil && briquettes.config.Backend != BackendMock {
		if err := writeRuntimeConfig(request.SessionDir, request.Runtime); err != nil {
			return "", err
		}
	}
	return briquettes.run(ctx, request, request.ReadOnly || briquettes.config.ReadOnly)
}

func (briquettes *Briquettes) run(ctx context.Context, request Request, reviewing bool) (string, error) {
	if briquettes.config.Backend == BackendMock {
		return runObservedMock(request, briquettes.config.MockResponse)
	}
	if briquettes.config.APIKey == "" {
		return "", fmt.Errorf("set %s for the %s backend", briquettes.config.KeyVariable, briquettes.config.Backend)
	}

	if briquettes.config.Backend == BackendClaude {
		return briquettes.runClaude(ctx, request)
	}
	return briquettes.runCodex(ctx, request, reviewing)
}

func (briquettes *Briquettes) execute(ctx context.Context, request Request, name string, args []string) (resultErr error) {
	// CommandContext uses the activity's context and deadline. The Go worker
	// starts the harness; Codex/Claude still owns all model/tool execution.
	command := exec.CommandContext(ctx, name, args...)
	if briquettes.config.Command != "" {
		command = exec.CommandContext(ctx, briquettes.config.Command, args...)
	}
	command.Dir = request.Repo
	command.Stdin = strings.NewReader(request.Prompt)
	streams, err := newObservedStreams(request)
	if err != nil {
		return fmt.Errorf("open process output: %w", err)
	}
	command.Stdout = streams.stdout.writer
	command.Stderr = streams.stderr.writer
	if request.SessionDir != "" {
		command.Env = briquettes.sessionEnvironment(request.SessionDir)
	}
	err = process.Run(ctx, command)
	if streams != nil {
		// Process.Run kills descendants before returning. Close our pipe ends
		// and join capture separately: slow storage must not alter process success.
		if captureErr := streams.finish(); captureErr != nil {
			if request.Observer != nil {
				request.Observer.CaptureError(captureErr)
			}
		}
	}
	if request.Observer != nil {
		var code *int
		if command.ProcessState != nil {
			value := command.ProcessState.ExitCode()
			code = &value
		}
		request.Observer.ProcessExited(code, err)
	}
	if err != nil {
		return fmt.Errorf("%s failed: %w", name, err)
	}
	return nil
}

const (
	streamStdout = "stdout"
	streamStderr = "stderr"
)

type streamOutput struct {
	destination io.Writer
	observer    Observer
	stream      string
}

// Write forwards process output and reports stream/capture failures to the observer.
func (w streamOutput) Write(data []byte) (int, error) {
	if w.destination != nil {
		n, err := w.destination.Write(data)
		if err == nil && n != len(data) {
			err = io.ErrShortWrite
		}
		if err != nil && w.observer != nil {
			w.observer.CaptureError(err)
		}
	}
	if w.observer != nil {
		w.observer.Output(w.stream, data)
	}
	return len(data), nil
}

// Result selectors identify the structured response requested from the harness.
