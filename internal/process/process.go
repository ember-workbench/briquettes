// Package process executes harness and build commands with cancellation.
package process

import (
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// Command is an argv invocation, not a shell expression. The coding harness
// can run its own shell tools; this wrapper never interpolates task text into one.
type Command struct {
	Name   string
	Args   []string
	Dir    string
	Input  string
	Output io.Writer
}

// Run kills the process group on cancellation so a retried Temporal activity
// does not leave the previous harness and its tool subprocesses writing files.
func Run(ctx context.Context, command Command) error {
	dir, input, out := command.Dir, command.Input, command.Output
	args := append([]string{command.Name}, command.Args...)
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = dir
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if err == syscall.ESRCH {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.WaitDelay = 5 * time.Second
	// Empty optional provider URLs must not override harness defaults.
	for _, value := range os.Environ() {
		// The acceptance subprocess doesn't need model credentials.
		if args[0] == "go" && (strings.HasPrefix(value, "CODEX_API_KEY=") || strings.HasPrefix(value, "ANTHROPIC_API_KEY=") || strings.HasPrefix(value, "OPENAI_API_KEY=")) {
			continue
		}
		if (strings.HasPrefix(value, "OPENAI_BASE_URL=") || strings.HasPrefix(value, "ANTHROPIC_BASE_URL=")) && strings.HasSuffix(value, "=") {
			continue
		}
		cmd.Env = append(cmd.Env, value)
	}
	return cmd.Run()
}
