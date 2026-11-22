// Command sandbox-tools executes one private local-style tool request inside a sandbox.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/ember-workbench/briquettes/internal/sandboxexec"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	if len(os.Args) != 2 {
		return fmt.Errorf("expected one request file")
	}
	f, err := os.Open(os.Args[1])
	if err != nil {
		return err
	}
	data, readErr := io.ReadAll(io.LimitReader(f, sandboxexec.MaxRequestBytes+1))
	closeErr := f.Close()
	removeErr := os.Remove(os.Args[1])
	if readErr != nil {
		return readErr
	}
	if closeErr != nil {
		return closeErr
	}
	if removeErr != nil {
		return removeErr
	}
	if len(data) > sandboxexec.MaxRequestBytes {
		return fmt.Errorf("request exceeds size limit")
	}
	var r sandboxexec.Request
	if err := json.Unmarshal(data, &r); err != nil {
		return err
	}
	_, err = fmt.Fprint(os.Stdout, sandboxexec.Execute(ctx, r.Workspace, r.Operation, r.Input))
	return err
}
