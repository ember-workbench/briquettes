// Package agent invokes agents using caller-supplied prompts and response contracts.
// It does not know workflow steps, Temporal, workspace leases or publication.
package agent

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
	"github.com/ember-workbench/briquettes/internal/harness"
)

// Harness runs a native agent and joins its process tree before returning.
type Harness interface {
	Run(context.Context, harness.Request) (string, error)
}

// Request supplies a complete prompt, response schema and caller-owned execution resources.
type Request struct {
	Runtime                        *agentconfig.Runtime
	Continuation                   *Continuation
	Directory, SessionRoot, Prompt string
	Schema                         []byte
	Stdout, Stderr                 io.Writer
	Observer                       harness.Observer
}

// Continuation selects one worker-owned home and exact native conversation.
type Continuation struct {
	Home           string
	NativeID       string
	RecordNativeID func(string) error
}

// Executor invokes a harness without owning the working directory.
type Executor struct{ Harness Harness }

// Invoke cleans fresh temporary homes and retains caller-owned conversation
// homes. Harness.Run stops and joins its process tree before returning.
func (e *Executor) Invoke(ctx context.Context, r Request) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if e.Harness == nil {
		return "", fmt.Errorf("agent harness is not configured")
	}
	if strings.TrimSpace(r.Directory) == "" || strings.TrimSpace(r.Prompt) == "" || len(r.Schema) == 0 {
		return "", fmt.Errorf("agent invocation requires directory, prompt and response schema")
	}
	request := harness.Request{
		Runtime:      r.Runtime,
		Repo:         r.Directory,
		Prompt:       r.Prompt,
		ResultSchema: r.Schema,
		Stdout:       r.Stdout,
		Stderr:       r.Stderr,
		Observer:     r.Observer,
	}
	if r.Continuation != nil {
		if strings.TrimSpace(r.Continuation.Home) == "" {
			return "", fmt.Errorf("conversation home is required")
		}
		request.SessionDir = r.Continuation.Home
		request.ResumeID = r.Continuation.NativeID
		request.NativeSession = r.Continuation.RecordNativeID
	} else {
		session, err := os.MkdirTemp(r.SessionRoot, "agent-session-")
		if err != nil {
			return "", err
		}
		defer func(path string) { _ = os.RemoveAll(path) }(session) // Best-effort temporary-file cleanup.
		request.SessionDir = session
	}
	return e.Harness.Run(ctx, request)
}
