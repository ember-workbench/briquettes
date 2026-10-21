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
	"sync"

	"github.com/ember-workbench/briquettes/internal/process"
)

const sessionTempPattern = "factory-session-"

type Config struct {
	Backend         string
	Model           string
	CLIVersion      string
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
// after a worker crash; the activity retries with the existing workspace files.
// Repo may survive retries; SessionDir must start empty and must not be resumed.
type Request struct {
	Prompt         string
	Repo           string
	LogPath        string
	Round          int
	SessionDir     string
	ResultSchema   []byte
	ResultContract string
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

func New(config Config) (*Briquettes, error) {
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
	return briquettes.run(ctx, request, request.ReadOnly || briquettes.config.ReadOnly)
}

func (briquettes *Briquettes) run(ctx context.Context, request Request, reviewing bool) (string, error) {
	if briquettes.config.Backend == BackendMock {
		return runObservedMock(request)
	}
	if briquettes.config.APIKey == "" {
		return "", fmt.Errorf("set %s for the %s backend", briquettes.config.KeyVariable, briquettes.config.Backend)
	}

	if briquettes.config.Backend == BackendClaude {
		return briquettes.runClaude(ctx, request, reviewing)
	}
	return briquettes.runCodex(ctx, request, reviewing)
}

func (briquettes *Briquettes) execute(ctx context.Context, request Request, name string, args []string) (resultErr error) {
	log, err := os.Create(request.LogPath)
	if err != nil {
		return fmt.Errorf("create harness log: %w", err)
	}
	defer func() {
		err := log.Close()
		if err != nil && request.Observer != nil {
			request.Observer.CaptureError(err)
		} else {
			resultErr = errors.Join(resultErr, err)
		}
	}()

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
	var streams *observedStreams
	if request.Observer != nil {
		streams, err = newObservedStreams(&observedLog{file: log, observer: request.Observer})
		if err != nil {
			return fmt.Errorf("open observed output: %w", err)
		}
		command.Stdout = streams.stdout.writer
		command.Stderr = streams.stderr.writer
	}
	if request.SessionDir != "" {
		command.Env = briquettes.sessionEnvironment(request.SessionDir)
	}
	err = process.Run(ctx, command)
	if streams != nil {
		// Process.Run kills descendants before returning. Close our pipe ends
		// and join capture separately: slow storage must not alter process success.
		if captureErr := streams.finish(); captureErr != nil {
			request.Observer.CaptureError(captureErr)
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
		return fmt.Errorf("%s failed: %w; log: %s", name, err, request.LogPath)
	}
	return nil
}

const (
	streamStdout = "stdout"
	streamStderr = "stderr"
)

type observedLog struct {
	mu       sync.Mutex
	file     *os.File
	observer Observer
	failed   bool
}
type streamOutput struct {
	log    *observedLog
	stream string
}

func (w streamOutput) Write(data []byte) (int, error) {
	w.log.observer.Output(w.stream, data)
	w.log.mu.Lock()
	defer w.log.mu.Unlock()
	if !w.log.failed {
		n, err := w.log.file.Write(data)
		if err == nil && n != len(data) {
			err = io.ErrShortWrite
		}
		if err != nil {
			w.log.failed = true
			w.log.observer.CaptureError(err)
		}
	}
	return len(data), nil
}

// Result selectors identify the structured response requested from the harness.
const (
	ResultImplementation = "implementation"
	ResultReview         = "review"
	ResultReport         = "report"
)
