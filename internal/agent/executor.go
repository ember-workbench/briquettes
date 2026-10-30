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
	Directory, SessionRoot, Prompt string
	Schema                         []byte
	Stdout, Stderr                 io.Writer
	Observer                       harness.Observer
}

// Executor invokes a harness in a fresh session without owning the working directory.
type Executor struct{ Harness Harness }

// Invoke owns one fresh session home, but never removes the caller's working
// directory. Harness.Run must stop and join its process tree before returning.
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
	session, err := os.MkdirTemp(r.SessionRoot, "agent-session-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(session)
	return e.Harness.Run(ctx, harness.Request{Runtime: r.Runtime, Repo: r.Directory, SessionDir: session, Prompt: r.Prompt, ResultSchema: r.Schema, Stdout: r.Stdout, Stderr: r.Stderr, Observer: r.Observer})
}
