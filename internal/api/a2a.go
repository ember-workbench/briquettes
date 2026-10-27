package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/a2aproject/a2a-go/a2a"
	"github.com/a2aproject/a2a-go/a2asrv"
	"github.com/ember-workbench/briquettes/internal/apiauth"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/logging"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

// a2aHandler adapts the SDK's typed requests to our application service. It uses
// Temporal as the task authority instead of adding a second, in-memory task store.
// The SDK owns wire parsing, JSON-RPC dispatch, serialization, and protocol errors.
type a2aHandler struct {
	unsupportedA2AMethods
	runs Runs
}

var _ a2asrv.RequestHandler = (*a2aHandler)(nil)

// OnSendMessage submits explicit factory metadata as an asynchronous job.
func (handler *a2aHandler) OnSendMessage(ctx context.Context, params *a2a.MessageSendParams) (a2a.SendMessageResult, error) {
	job, err := runFromMessage(params)
	if err != nil {
		return nil, err
	}
	ctx = runLogContext(ctx, job.ID)
	ctx = logging.Enrich(ctx, slog.String(logging.Workflow, job.Workflow))
	submission, err := handler.runs.Submit(ctx, job)
	if err != nil {
		return nil, a2aError(err)
	}
	return taskFromStatus(Status{
		ID:                submission.RunID,
		PlanID:            submission.PlanID,
		State:             RunStateRunning,
		ExecutionProgress: &execution.Progress{Stage: execution.ProgressStageQueued},
	})
}

// OnGetTask translates the persisted job status into an A2A task.
func (handler *a2aHandler) OnGetTask(ctx context.Context, params *a2a.TaskQueryParams) (*a2a.Task, error) {
	if params == nil {
		return nil, a2a.ErrInvalidParams
	}
	ctx = runLogContext(ctx, string(params.ID))
	status, err := handler.runs.Status(ctx, string(params.ID))
	if err != nil {
		return nil, a2aError(err)
	}
	return taskFromStatus(status)
}

// OnCancelTask requests cancellation and returns the observed job status.
func (handler *a2aHandler) OnCancelTask(ctx context.Context, params *a2a.TaskIDParams) (*a2a.Task, error) {
	if params == nil {
		return nil, a2a.ErrInvalidParams
	}
	id := string(params.ID)
	ctx = runLogContext(ctx, id)
	status, err := handler.runs.Status(ctx, id)
	if err != nil {
		return nil, a2aError(err)
	}
	if status.State != RunStateRunning {
		return nil, a2a.ErrTaskNotCancelable
	}
	if err := handler.runs.Cancel(ctx, id); err != nil {
		return nil, a2aError(err)
	}
	// Temporal cancellation is cooperative. Return the observed state, not a
	// claim that the harness has stopped; subsequent polls report completion.
	return taskFromStatus(status)
}

func runFromMessage(params *a2a.MessageSendParams) (Request, error) {
	if params == nil || params.Message == nil || params.Message.ID == "" || params.Message.Role != a2a.MessageRoleUser {
		return Request{}, fmt.Errorf("a user message with messageId is required: %w", a2a.ErrInvalidParams)
	}
	if params.Config != nil && params.Config.Blocking != nil && *params.Config.Blocking {
		return Request{}, fmt.Errorf("use blocking:false and poll tasks/get: %w", a2a.ErrInvalidParams)
	}

	var options struct {
		Repository string            `json:"repository"`
		Workflow   string            `json:"workflow"`
		Inputs     map[string]string `json:"inputs"`
	}

	if value, exists := params.Metadata["factory"]; exists {
		encoded, err := json.Marshal(value)
		if err != nil {
			return Request{}, a2a.ErrInvalidParams
		}
		decoder := json.NewDecoder(bytes.NewReader(encoded))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&options); err != nil {
			return Request{}, a2a.ErrInvalidParams
		}
	}
	// Stable IDs make a retransmitted message address the original workflow.
	sum := sha256.Sum256([]byte("factory:" + params.Message.ID))
	return Request{
		ID:           hex.EncodeToString(sum[:16]),
		RepositoryID: options.Repository,
		Workflow:     options.Workflow,
		Inputs:       options.Inputs,
	}, nil
}

func taskFromStatus(status Status) (*a2a.Task, error) {
	now := time.Now().UTC()
	task := &a2a.Task{
		ID:        a2a.TaskID(status.ID),
		ContextID: status.ID,
		Status:    a2a.TaskStatus{State: taskState(status.State), Timestamp: &now},
		Metadata:  map[string]any{"factory": status},
	}
	if status.ExecutionResult != nil {
		report, err := json.Marshal(status.ExecutionResult)
		if err != nil {
			return nil, err
		}
		task.Artifacts = []*a2a.Artifact{{
			ID:    "result",
			Name:  "Factory result",
			Parts: a2a.ContentParts{a2a.TextPart{Text: string(report)}},
		}}
	}
	return task, nil
}

func taskState(state string) a2a.TaskState {
	switch state {
	case RunStateCompleted:
		return a2a.TaskStateCompleted
	case RunStateFailed, RunStateTimedOut:
		return a2a.TaskStateFailed
	case RunStateCanceled, RunStateTerminated:
		return a2a.TaskStateCanceled
	default:
		return a2a.TaskStateWorking
	}
}

func a2aError(err error) error {
	var saved *SubmissionError
	if errors.As(err, &saved) {
		return a2a.NewError(a2a.ErrInternalError, saved.Error()).WithDetails(map[string]any{"run_id": saved.Submission.RunID, "plan_id": saved.Submission.PlanID, "status_url": saved.Submission.StatusURL})
	}

	switch {
	case errors.Is(err, ErrInvalidRun), errors.Is(err, ErrRunConflict):
		return fmt.Errorf("%v: %w", err, a2a.ErrInvalidParams)
	case errors.Is(err, ErrRunNotFound):
		return a2a.ErrTaskNotFound
	default:
		return fmt.Errorf("%v: %w", err, a2a.ErrInternalError)
	}
}

func agentCard(publicURL string) *a2a.AgentCard {
	return &a2a.AgentCard{
		Security:           []a2a.SecurityRequirements{{a2a.SecuritySchemeName(apiauth.SecuritySchemeName): {}}},
		SecuritySchemes:    a2a.NamedSecuritySchemes{a2a.SecuritySchemeName(apiauth.SecuritySchemeName): a2a.HTTPAuthSecurityScheme{Scheme: apiauth.Scheme}},
		Name:               "software_factory",
		Description:        "Run configured durable workflows using ordinary activities and agent operations.",
		Version:            "1.0.0",
		ProtocolVersion:    "0.3.0",
		URL:                strings.TrimRight(publicURL, "/") + wire.A2APath,
		PreferredTransport: a2a.TransportProtocolJSONRPC,
		DefaultInputModes:  []string{"text/plain"},
		DefaultOutputModes: []string{"text/plain"},
		Skills: []a2a.AgentSkill{{
			ID:          "implement",
			Name:        "Implement and review",
			Description: "Select a configured workflow through factory metadata and return its durable results.",
			Tags:        []string{"coding", "review"},
		}},
	}
}
