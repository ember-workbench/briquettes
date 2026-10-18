// Package agent owns fresh persona invocations and their durable handoffs.
// Mechanical Git and publishing operations are separate activities.
package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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
	VerifyCheckout(context.Context, *contracts.CandidateRef, *workspace.Lease) error
}

// WorkspaceCommitter lets implementation commit under its existing lease, avoiding
// a second acquisition of the same lock. Success includes a clean candidate check.
type WorkspaceCommitter interface {
	CommitWorkspace(context.Context, contracts.CommitInput, *workspace.Lease) (contracts.CommitResult, error)
	VerifyCandidate(context.Context, contracts.CandidateRef, *workspace.Lease) error
}

// Activities binds one private persona workspace and harness to typed agent work.
// Worker routing alone does not grant this persona another worker’s credentials.
type Activities struct {
	Committer  WorkspaceCommitter
	Harness    Harness
	Workspaces *workspace.Manager
	Artifacts  *artifact.Store
	Persona    contracts.PersonaDescriptor
	Checkouts  CheckoutVerifier
}

func (a *Activities) acquire(ctx context.Context, inv contracts.Invocation, id contracts.AgentIdentity, input contracts.AgentContext, contract string) (*workspace.Lease, error) {
	if id.PersonaID != a.Persona.ID || id.PersonaRevision != a.Persona.Revision || input.PersonaInstructions != a.Persona.Instructions || input.ResultContract != contract || !slices.Contains(a.Persona.ResultContracts, contract) {
		return nil, temporal.NewNonRetryableApplicationError("persona, revision, instructions or result contract mismatch", "InvalidPersona", nil)
	}
	if contract == "implementation" || contract == "review" {
		expected := contracts.WorkspaceID{JobID: inv.JobID, PersonaID: id.PersonaID}
		if input.Checkout == nil || *input.Checkout != expected || a.Checkouts == nil {
			return nil, temporal.NewNonRetryableApplicationError("activity requires git.checkout for its job and persona", "InvalidCheckout", nil)
		}
	}
	return a.Workspaces.Acquire(ctx, contracts.WorkspaceID{JobID: inv.JobID, PersonaID: id.PersonaID})
}

// invoke creates an independent session home beside the persistent workspace.
// The session is removed on return; its invocation log stays for diagnosis.
// A retry can inspect partial working files without resuming a conversation.
func (a *Activities) invoke(ctx context.Context, lease *workspace.Lease, inv contracts.Invocation, input contracts.AgentContext) (string, error) {
	checkout, notes := lease.Path(), ""
	if input.ResultContract == "review" {
		checkout = filepath.Join(lease.Path(), "candidate")
		notes = filepath.Join(lease.Path(), "notes")
	}
	instructionFiles, err := loadInstructionFiles(checkout, input.InstructionFiles)
	if err != nil {
		return "", err
	}
	logs, err := os.MkdirTemp(filepath.Dir(lease.Path()), fmt.Sprintf(".invoke-%s-%d-", inv.StepID, inv.Visit))
	if err != nil {
		return "", err
	}
	session := filepath.Join(logs, "session")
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
	return a.Harness.Run(ctx, harness.Request{Repo: checkout, SessionDir: session, LogPath: filepath.Join(logs, "harness.log"), Round: inv.Visit, Prompt: BuildPrompt(input, contracts.InvocationContext{InstructionFiles: instructionFiles, Workspace: checkout, Notes: notes, Visit: inv.Visit, Attempt: attempt, ResultContract: input.ResultContract}), ResultSchema: schema, ResultContract: input.ResultContract, ReadOnly: input.ResultContract == "review"})
}

func heartbeat(ctx context.Context) func() {
	if !activity.IsActivity(ctx) {
		return func() {}
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(10 * time.Second)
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
