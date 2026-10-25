// Package agent owns fresh worker invocations and their durable handoffs.
// Mechanical Git and publishing operations are separate activities.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/capture"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/gitops"
	"github.com/ember-workbench/briquettes/internal/harness"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/logging"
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
	VerifyCheckout(context.Context, gitops.CandidateRef, *workspace.Lease) error
}

type ContentPublisher interface {
	Put(context.Context, string, string, io.Reader) (artifact.Ref, error)
}
type ReceiptStore interface {
	LoadReceipt(context.Context, execution.Invocation, string, any) (bool, error)
	SaveReceipt(context.Context, execution.Invocation, string, any) error
}

// Activities binds one private worker workspace and harness to typed agent work.
// Worker routing alone does not grant this worker another worker’s credentials.
type Activities struct {
	Harness                    Harness
	Workspaces                 *workspace.Manager
	Receipts                   ReceiptStore
	Publisher                  ContentPublisher
	Checkouts                  CheckoutVerifier
	Capture                    *capture.Factory
	StdoutLogger, StderrLogger *slog.Logger
}

const (
	notesDirectory                   = "notes"
	acceptedImplementationsDirectory = "accepted-implementations"
	acceptedReviewsDirectory         = "accepted-reviews"
	acceptedReportsDirectory         = "accepted-reports"
	invocationLogPattern             = ".invoke-%s-%d-"
	sessionDirectory                 = "session"
	heartbeatInterval                = 10 * time.Second
)

func (a *Activities) acquire(ctx context.Context, inv execution.Invocation, input AgentContext, id workspace.ID, contract string) (*workspace.Lease, error) {
	if input.ResultContract != contract {
		return nil, temporal.NewNonRetryableApplicationError("agent result contract mismatch", "InvalidAgentMode", nil)
	}
	if err := id.ValidateFor(inv, a.Workspaces.Owner(), workspace.PhaseAgent); err != nil {
		return nil, temporal.NewNonRetryableApplicationError(err.Error(), "InvalidWorkspace", nil)
	}
	if contract != harness.ResultReport && (input.Candidate == nil || a.Checkouts == nil) {
		return nil, temporal.NewNonRetryableApplicationError("activity requires a prepared source", "InvalidCheckout", nil)
	}
	return a.Workspaces.Acquire(ctx, id)
}

// invoke creates an independent session home beside the persistent workspace.
// The CLI session is removed on return; process output goes to container logs.
// A retry can inspect partial working files without resuming a conversation.
func (a *Activities) invoke(ctx context.Context, lease *workspace.Lease, inv execution.Invocation, input AgentContext, accept func(string) error) error {
	checkout, notes := lease.Path(), ""
	if input.ResultContract == harness.ResultReview {
		notes = filepath.Join(lease.Dir(), notesDirectory)
		if err := os.MkdirAll(notes, 0700); err != nil {
			return err
		}
	}
	instructionFiles, err := loadInstructionFiles(checkout, input.InstructionFiles)
	if err != nil {
		return err
	}
	logs, err := os.MkdirTemp(lease.Dir(), fmt.Sprintf(invocationLogPattern, inv.StepID, inv.Visit))
	if err != nil {
		return err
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
		return err
	}
	runtime := InvocationContext{
		InstructionFiles: instructionFiles,
		Workspace:        checkout,
		Notes:            notes,
		Visit:            inv.Visit,
		Attempt:          attempt,
		ResultContract:   input.ResultContract,
	}
	request := harness.Request{
		Runtime:        input.Runtime,
		Repo:           checkout,
		SessionDir:     session,
		Round:          inv.Visit,
		Prompt:         BuildPrompt(input, runtime),
		ResultSchema:   schema,
		ResultContract: input.ResultContract,
	}
	var observation *capture.Session
	if a.Capture != nil {
		correlation := history.Correlation{
			JobID:          inv.JobID,
			StepID:         inv.StepID,
			Visit:          inv.Visit,
			WorkerID:       inv.WorkerID,
			WorkerRevision: inv.WorkerRevision,
		}
		var provider *history.ProviderReference
		if activity.IsActivity(ctx) {
			info := activity.GetInfo(ctx)
			provider = &history.ProviderReference{
				Namespace:  info.WorkflowNamespace,
				WorkflowID: info.WorkflowExecution.ID,
				RunID:      info.WorkflowExecution.RunID,
				ActivityID: info.ActivityID,
				Attempt:    int(info.Attempt),
			}
			correlation.ExecutionID = history.ExecutionID(provider.Namespace, inv.JobID, provider.RunID)
			correlation.AttemptID = history.AttemptID(provider.Namespace, inv.JobID, provider.RunID, provider.ActivityID, provider.Attempt)
		}
		supplied, err := json.Marshal(struct {
			Input      AgentContext      `json:"input"`
			Invocation InvocationContext `json:"invocation"`
		}{input, runtime})
		if err != nil {
			return err
		}
		observation, err = a.Capture.Begin(ctx, capture.SessionInput{
			Runtime:     input.Runtime,
			Correlation: correlation,
			Provider:    provider,
			Directory:   logs,
			Prompt:      request.Prompt,
			Schema:      schema,
			Context:     supplied,
		})
		if err != nil {
			return fmt.Errorf("establish durable agent capture: %w", err)
		}
		defer observation.Finish()
		ctx = logging.Enrich(ctx, slog.String(logging.ExecutionID, correlation.ExecutionID), slog.String(logging.AttemptID, correlation.AttemptID), slog.String(logging.SessionID, observation.ID()))
		request.Observer = observation
	}
	ctx = logging.Enrich(ctx, slog.String(logging.JobID, inv.JobID), slog.String(logging.WorkerID, inv.WorkerID), slog.String(logging.StepID, inv.StepID), slog.Int(logging.Visit, inv.Visit))
	request.Stdout = logging.NewStreamWriter(ctx, a.StdoutLogger, history.StreamStdout)
	request.Stderr = logging.NewStreamWriter(ctx, a.StderrLogger, history.StreamStderr)
	response, runErr := a.Harness.Run(ctx, request)
	if observation != nil && (response != "" || runErr == nil) {
		observation.Response([]byte(response))
	}
	if runErr != nil {
		return runErr
	}
	acceptErr := accept(response)
	if observation != nil {
		observation.Accept(acceptErr)
	}
	return acceptErr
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

func (a *Activities) verifyCheckout(ctx context.Context, source gitops.CandidateRef, lease *workspace.Lease) error {
	err := a.Checkouts.VerifyCheckout(ctx, source, lease)
	var validation *gitops.ValidationError
	if errors.As(err, &validation) {
		return temporal.NewNonRetryableApplicationError(validation.Error(), gitops.ValidationErrorType, nil)
	}
	return err
}
