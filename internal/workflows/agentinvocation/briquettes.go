// Package agentinvocation records and runs one agent invocation within a Temporal activity.
package agentinvocation

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.temporal.io/sdk/activity"

	"github.com/ember-workbench/briquettes/internal/agent"
	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
	"github.com/ember-workbench/briquettes/internal/agent/sessions"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/capture"
	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// Invoker executes a complete agent request without knowing the owning step.
type Invoker interface {
	Invoke(context.Context, agent.Request) (string, error)
}

// Briquettes owns invocation observation and the heartbeat for the admitted call.
// The caller owns its workspace lease and decides whether to accept the response.
type Briquettes struct {
	Executor                   Invoker
	Capture                    *capture.Factory
	StdoutLogger, StderrLogger *slog.Logger
}

const invocationLogPattern = ".invoke-%s-%d-"
const heartbeatInterval = 10 * time.Second
const conversationsDirectory = "conversations"

// Call supplies invocation identity, capture context and the owner's prompt/schema.
type Call struct {
	Invocation   steps.Invocation
	Runtime      *agentconfig.Runtime
	Input        any
	Prompt       string
	Schema       []byte
	Conversation string
}

// Invoke captures one agent call and applies acceptance while the caller retains its lease.
func (a *Briquettes) Invoke(ctx context.Context, lease *workspace.Lease, call Call, accept func(string) error) error {
	if call.Conversation != "" && call.Conversation != sessions.Fresh && call.Conversation != sessions.Resume {
		return fmt.Errorf("invalid conversation mode %q", call.Conversation)
	}
	if call.Runtime != nil && strings.TrimSpace(call.Runtime.Instructions) != "" {
		call.Prompt = "Agent instructions:\n" + call.Runtime.Instructions + "\n\n" + call.Prompt
	}
	var conversation *sessions.Conversation
	if call.Conversation == sessions.Resume {
		if !steps.ValidID(call.Invocation.StepID) || call.Invocation.Visit < 1 {
			return fmt.Errorf("invalid conversation invocation")
		}
		identity, err := artifact.InputDigest(struct {
			Runtime *agentconfig.Runtime `json:"runtime"`
			Schema  json.RawMessage      `json:"schema"`
		}{call.Runtime, call.Schema})
		if err != nil {
			return err
		}
		conversation, err = sessions.Open(ctx, filepath.Join(lease.Dir(), conversationsDirectory, call.Invocation.StepID), identity, call.Invocation.Visit == 1)
		if err != nil {
			return err
		}
	}
	logs, err := os.MkdirTemp(lease.Dir(), fmt.Sprintf(invocationLogPattern, call.Invocation.StepID, call.Invocation.Visit))
	if err != nil {
		return err
	}
	stop := heartbeat(ctx)
	defer stop()
	var observation *capture.Session
	var observerRequest agent.Request
	observerRequest = agent.Request{Runtime: call.Runtime, Directory: lease.Path(), SessionRoot: logs, Prompt: call.Prompt, Schema: call.Schema}
	inv := call.Invocation
	if a.Capture != nil {
		correlation := events.Correlation{ExecutionID: inv.ExecutionID, StepID: inv.StepID, Visit: inv.Visit, WorkerID: inv.WorkerID, WorkerRevision: inv.WorkerRevision}
		var provider *events.TemporalReference
		if activity.IsActivity(ctx) {
			info := activity.GetInfo(ctx)
			provider = &events.TemporalReference{Namespace: info.WorkflowNamespace, WorkflowID: info.WorkflowExecution.ID, RunID: info.WorkflowExecution.RunID, ActivityID: info.ActivityID, Attempt: int(info.Attempt)}
			correlation.TemporalExecutionID = events.TemporalExecutionID(provider.Namespace, inv.ExecutionID, provider.RunID)
			correlation.AttemptID = events.AttemptID(provider.Namespace, inv.ExecutionID, provider.RunID, provider.ActivityID, provider.Attempt)
		}
		supplied, err := json.Marshal(struct {
			Input      any              `json:"input"`
			Invocation steps.Invocation `json:"invocation"`
		}{call.Input, inv})
		if err != nil {
			return err
		}
		observation, err = a.Capture.Begin(ctx, capture.SessionInput{Runtime: call.Runtime, Correlation: correlation, Temporal: provider, Directory: logs, Prompt: call.Prompt, Schema: call.Schema, Context: supplied})
		if err != nil {
			return fmt.Errorf("establish durable agent capture: %w", err)
		}
		defer observation.Finish()
		ctx = logging.Enrich(ctx, slog.String(logging.TemporalExecutionID, correlation.TemporalExecutionID), slog.String(logging.AttemptID, correlation.AttemptID), slog.String(logging.SessionID, observation.ID()))
		observerRequest.Observer = observation
	}
	ctx = logging.Enrich(ctx, slog.String(logging.ExecutionID, inv.ExecutionID), slog.String(logging.WorkerID, inv.WorkerID), slog.String(logging.StepID, inv.StepID), slog.Int(logging.Visit, inv.Visit))
	observerRequest.Stdout = logging.NewStreamWriter(ctx, a.StdoutLogger, events.StreamStdout)
	observerRequest.Stderr = logging.NewStreamWriter(ctx, a.StderrLogger, events.StreamStderr)
	if a.Executor == nil {
		return fmt.Errorf("agent executor is not configured")
	}
	if conversation != nil {
		observerRequest.Continuation = &agent.Continuation{
			Home:     conversation.Home(),
			NativeID: conversation.NativeID(),
			RecordNativeID: func(id string) error {
				return conversation.RecordNativeID(ctx, id)
			},
		}
	}
	response, runErr := a.Executor.Invoke(ctx, observerRequest)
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
