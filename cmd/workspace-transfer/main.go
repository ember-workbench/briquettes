// workspace-transfer is an SSH forced command. It permits only rrsync's file
// transfer protocol and waits for local workspace writers before serving it.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/workspace"
	"github.com/ember-workbench/briquettes/pkg/process"
)

const (
	restrictedRsync = "/usr/bin/rrsync"
	helperRoot      = "/workspaces"
)

func main() {
	// stdout carries the rsync protocol, not application logs.
	logging.Configure(os.Stderr, "workspace-transfer")
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()
	if err := run(ctx); err != nil {
		slog.ErrorContext(ctx, "workspace transfer failed", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	root := os.Getenv(workspace.EnvRoot)
	if root == "" {
		root = helperRoot
	}
	lock, err := workspace.AcquireStateWrite(ctx, root)
	if err != nil {
		return err
	}
	defer func(close func() error) { _ = close() }(lock.Close) // Best-effort cleanup.
	command := exec.CommandContext(ctx, restrictedRsync, root)
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, os.Stdout, os.Stderr
	return process.Run(ctx, command)
}
