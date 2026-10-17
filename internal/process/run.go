//go:build linux || darwin

// Package process owns the lifetime of an invocation and its subprocess group.
package process

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// Run owns its subprocess group. Cancellation kills descendants before
// returning, so the activity may then release exclusive workspace ownership.
func Run(ctx context.Context, command *exec.Cmd) error {
	command.WaitDelay = time.Second
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error {
		err := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	if err := command.Start(); err != nil {
		return err
	}
	err := command.Wait()
	// A CLI can exit while a child still holds a log descriptor or writes files.
	// The process group belongs only to this invocation, never another worker.
	_ = syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}
