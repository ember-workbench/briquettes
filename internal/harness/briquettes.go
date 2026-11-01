// Package harness adapts existing coding CLIs. It does not implement a model
// loop: Codex or Claude owns tool calling, command execution, and model context.
package harness

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
	"github.com/ember-workbench/briquettes/pkg/process"
)

const sessionTempPattern = "factory-session-"

// Config supplies process wiring and optional isolated-test mock substitution.
// Native model, provider, tools and permissions come from each request Runtime.
type Config struct {
	MockResponse func(Request) (string, error)
	Backend      string
	Command      string
	PassEnv      []string
}

// Request supplies one invocation and optional exact native continuation.
// The caller owns the workspace and any retained home across invocations.
type Request struct {
	Runtime        *agentconfig.Runtime
	Prompt         string
	Repo           string
	Stdout, Stderr io.Writer
	SessionDir     string
	ResultSchema   []byte
	Observer       Observer
	ResumeID       string
	NativeSession  func(string) error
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
	config  Config
	backend string
	runtime *agentconfig.Runtime
	apiKey  string
}

// New constructs a briquettes; an empty backend selects the native CLI per request.
func New(config Config) (*Briquettes, error) {
	if config.Backend == BackendMock && config.MockResponse == nil {
		return nil, fmt.Errorf("mock responder is not configured")
	}
	switch config.Backend {
	case "", BackendMock:
	default:
		return nil, fmt.Errorf("unsupported harness backend %q", config.Backend)
	}
	return &Briquettes{config: config, backend: config.Backend}, nil
}

// Run invokes the configured CLI in a fresh or retained private home.
// Only an explicit native ID selects a conversation to resume.
func (briquettes *Briquettes) Run(ctx context.Context, request Request) (string, error) {
	var err error
	if request.Runtime == nil && briquettes.backend != BackendMock {
		return "", fmt.Errorf("agent runtime is required to select a harness")
	}
	if request.Runtime != nil {
		briquettes, err = briquettes.configuredBriquettes(request.Runtime)
		if err != nil {
			return "", err
		}
	}
	if request.ResumeID != "" {
		if request.SessionDir == "" {
			return "", fmt.Errorf("native history requires a retained private home")
		}
		if err := validateNativeHistory(ctx, request.SessionDir, briquettes.backend, request.ResumeID); err != nil {
			return "", err
		}
	}
	if request.SessionDir == "" {
		request.SessionDir, err = os.MkdirTemp("", sessionTempPattern)
		if err != nil {
			return "", err
		}
		defer func(path string) { _ = os.RemoveAll(path) }(request.SessionDir) // Best-effort temporary-file cleanup.
	}
	retained := request.ResumeID != "" || request.NativeSession != nil
	if err := briquettes.prepareSession(request.SessionDir, retained); err != nil {
		return "", err
	}
	if briquettes.backend != BackendMock {
		if err := writeRuntimeConfig(request.SessionDir, request.Runtime); err != nil {
			return "", err
		}
	}
	if request.NativeSession == nil && request.ResumeID == "" {
		return briquettes.run(ctx, request)
	}
	call, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	identity := &nativeIdentityOutput{
		backend: briquettes.backend, expected: request.ResumeID,
		record: request.NativeSession, cancel: cancel,
	}
	request.Stdout = io.MultiWriter(identity, request.stdoutOrDiscard())
	response, err := briquettes.run(call, request)
	if len(identity.line) > 0 && identity.id == "" && identity.err == nil {
		identity.consumeLine()
	}
	if identity.err != nil {
		return response, errors.Join(err, identity.err)
	}
	if err == nil && identity.id == "" {
		return response, fmt.Errorf("native agent did not emit a conversation identity")
	}
	return response, err
}

func (briquettes *Briquettes) run(ctx context.Context, request Request) (string, error) {
	if briquettes.backend == BackendMock {
		return runObservedMock(ctx, request, briquettes.config.MockResponse)
	}
	if briquettes.backend == BackendClaude {
		return briquettes.runClaude(ctx, request)
	}
	return briquettes.runCodex(ctx, request)
}

func (briquettes *Briquettes) execute(ctx context.Context, request Request, name string, args []string, output stdoutMode) (resultErr error) {
	// CommandContext uses the activity's context and deadline. The Go worker
	// starts the harness; Codex/Claude still owns all model/tool execution.
	command := exec.CommandContext(ctx, name, args...)
	if briquettes.config.Command != "" {
		command = exec.CommandContext(ctx, briquettes.config.Command, args...)
	}
	command.Dir = request.Repo
	command.Stdin = strings.NewReader(request.Prompt)
	streams, err := newObservedStreams(request, output)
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
