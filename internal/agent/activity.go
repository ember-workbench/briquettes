// Package agent owns fresh worker invocations and their durable handoffs.
// Mechanical Git and publishing operations are separate activities.
package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/harness"
	"github.com/ember-workbench/briquettes/internal/workspace"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
)

// Harness runs one agent invocation. It receives explicit prompt data and a
// session directory, while the activity retains ownership of the workspace lease.
type Harness interface {
	Run(context.Context, harness.Request) (string, error)
}
type CheckoutVerifier interface {
	VerifyCheckout(context.Context, contracts.CandidateRef, *workspace.Lease) error
}

// Activities binds one private worker workspace and harness to typed agent work.
// Worker routing alone does not grant this worker another worker’s credentials.
type Activities struct {
	Harness    Harness
	Workspaces *workspace.Manager
	Artifacts  *artifact.Store
	Checkouts  CheckoutVerifier
}

const (
	notesDirectory                   = "notes"
	acceptedImplementationsDirectory = "accepted-implementations"
	invocationLogPattern             = ".invoke-%s-%d-"
	sessionDirectory                 = "session"
	harnessLogFile                   = "harness.log"
	heartbeatInterval                = 10 * time.Second
)

func (a *Activities) acquire(ctx context.Context, inv contracts.Invocation, input contracts.AgentContext, id contracts.WorkspaceID, contract string) (*workspace.Lease, error) {
	if input.ResultContract != contract {
		return nil, temporal.NewNonRetryableApplicationError("agent result contract mismatch", "InvalidAgentMode", nil)
	}
	if err := id.ValidateFor(inv, a.Workspaces.Owner(), contracts.PhaseAgent); err != nil {
		return nil, temporal.NewNonRetryableApplicationError(err.Error(), "InvalidWorkspace", nil)
	}
	if contract != contracts.ResultReport && (input.Candidate == nil || a.Checkouts == nil) {
		return nil, temporal.NewNonRetryableApplicationError("activity requires a prepared source", "InvalidCheckout", nil)
	}
	return a.Workspaces.Acquire(ctx, id)
}

// invoke creates an independent session home beside the persistent workspace.
// The session is removed on return; its invocation log stays for diagnosis.
// A retry can inspect partial working files without resuming a conversation.
func (a *Activities) invoke(ctx context.Context, lease *workspace.Lease, inv contracts.Invocation, input contracts.AgentContext) (string, error) {
	checkout, notes := lease.Path(), ""
	if input.ResultContract == contracts.ResultReview {
		notes = filepath.Join(lease.Dir(), notesDirectory)
		if err := os.MkdirAll(notes, 0700); err != nil {
			return "", err
		}
	}
	instructionFiles, err := loadInstructionFiles(checkout, input.InstructionFiles)
	if err != nil {
		return "", err
	}
	logs, err := os.MkdirTemp(lease.Dir(), fmt.Sprintf(invocationLogPattern, inv.StepID, inv.Visit))
	if err != nil {
		return "", err
	}
	session := filepath.Join(logs, sessionDirectory)
	defer os.RemoveAll(session)
	attempt := 1
	if activity.IsActivity(ctx) {
		attempt = int(activity.GetInfo(ctx).Attempt)
	}
	stop := heartbeat(ctx)
	defer stop()
	schema, err := responseSchema(input.ResultContract)
	if err != nil {
		return "", err
	}
	return a.Harness.Run(ctx, harness.Request{Repo: checkout, SessionDir: session, LogPath: filepath.Join(logs, harnessLogFile), Round: inv.Visit, Prompt: BuildPrompt(input, contracts.InvocationContext{InstructionFiles: instructionFiles, Workspace: checkout, Notes: notes, Visit: inv.Visit, Attempt: attempt, ResultContract: input.ResultContract}), ResultSchema: schema, ResultContract: input.ResultContract, ReadOnly: false})
}

func heartbeat(ctx context.Context) func() {
	if !activity.IsActivity(ctx) {
		return func() {}
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(heartbeatInterval)
		defer ticker.Stop()
		for {
			activity.RecordHeartbeat(ctx, "agent invocation running")
			select {
			case <-stop:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() { close(stop); <-done }
}

func (a *Activities) verifyCheckout(ctx context.Context, source contracts.CandidateRef, lease *workspace.Lease) error {
	err := a.Checkouts.VerifyCheckout(ctx, source, lease)
	var validation *contracts.GitValidationError
	if errors.As(err, &validation) {
		return temporal.NewNonRetryableApplicationError(validation.Error(), contracts.GitValidationErrorType, nil)
	}
	return err
}
