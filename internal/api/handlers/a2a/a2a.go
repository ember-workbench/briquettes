package a2a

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

	apiauth "github.com/ember-workbench/briquettes/internal/api/auth"
	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	"github.com/ember-workbench/briquettes/internal/logging"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

// a2aHandler adapts the SDK's typed requests to our application service. It uses
// Temporal as the task authority instead of adding a second, in-memory task store.
// The SDK owns wire parsing, JSON-RPC dispatch, serialization, and protocol errors.
type a2aHandler struct {
	unsupportedA2AMethods
	executions Executions
}

var _ a2asrv.RequestHandler = (*a2aHandler)(nil)

// OnSendMessage submits explicit factory metadata as an asynchronous job.
func (handler *a2aHandler) OnSendMessage(ctx context.Context, params *a2a.MessageSendParams) (a2a.SendMessageResult, error) {
	job, err := executionFromMessage(params)
	if err != nil {
		return nil, err
	}
	ctx = executionLogContext(ctx, job.ID)
	ctx = logging.Enrich(ctx, slog.String(logging.Workflow, job.Workflow))
	submission, err := handler.executions.Submit(ctx, job)
	if err != nil {
		return nil, a2aError(err)
	}
	return taskFromStatus(executionmodel.Execution{
		ID:                submission.ExecutionID,
		PlanID:            submission.PlanID,
		State:             executionmodel.StateRunning,
		ExecutionProgress: &executionmodel.Progress{Stage: executionmodel.ProgressStageQueued},
	})
}

// OnGetTask translates the persisted job status into an A2A task.
func (handler *a2aHandler) OnGetTask(ctx context.Context, params *a2a.TaskQueryParams) (*a2a.Task, error) {
	if params == nil {
		return nil, a2a.ErrInvalidParams
	}
	ctx = executionLogContext(ctx, string(params.ID))
	status, err := handler.executions.Status(ctx, string(params.ID))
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
	ctx = executionLogContext(ctx, id)
	status, err := handler.executions.Status(ctx, id)
	if err != nil {
		return nil, a2aError(err)
	}
	if status.State != executionmodel.StateRunning {
		return nil, a2a.ErrTaskNotCancelable
	}
	if err := handler.executions.Cancel(ctx, id); err != nil {
		return nil, a2aError(err)
	}
	// Temporal cancellation is cooperative. Return the observed state, not a
	// claim that the harness has stopped; subsequent polls report completion.
	return taskFromStatus(status)
}

const a2aMessageIdentityPrefix = "factory:"
const a2aIdentityHashBytes = 16

func executionFromMessage(params *a2a.MessageSendParams) (executionapp.Request, error) {
	if params == nil || params.Message == nil || params.Message.ID == "" || params.Message.Role != a2a.MessageRoleUser {
		return executionapp.Request{}, fmt.Errorf("a user message with messageId is required: %w", a2a.ErrInvalidParams)
	}
	if params.Config != nil && params.Config.Blocking != nil && *params.Config.Blocking {
		return executionapp.Request{}, fmt.Errorf("use blocking:false and poll tasks/get: %w", a2a.ErrInvalidParams)
	}

	var options struct {
		Repository string                     `json:"repository"`
		Workflow   string                     `json:"workflow"`
		Inputs     map[string]json.RawMessage `json:"inputs"`
	}

	if value, exists := params.Metadata["factory"]; exists {
		encoded, err := json.Marshal(value)
		if err != nil {
			return executionapp.Request{}, a2a.ErrInvalidParams
		}
		decoder := json.NewDecoder(bytes.NewReader(encoded))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&options); err != nil {
			return executionapp.Request{}, a2a.ErrInvalidParams
		}
	}
	var inputs map[string]string
	if options.Inputs != nil {
		inputs = make(map[string]string, len(options.Inputs))
		for key, raw := range options.Inputs {
			var value string
			if stepcontract.Decode(raw, &value) != nil {
				return executionapp.Request{}, a2a.ErrInvalidParams
			}
			inputs[key] = value
		}
	}
	// Stable IDs make a retransmitted message address the original workflow.
	sum := sha256.Sum256([]byte(a2aMessageIdentityPrefix + params.Message.ID))
	return executionapp.Request{
		ID:           hex.EncodeToString(sum[:a2aIdentityHashBytes]),
		RepositoryID: options.Repository,
		Workflow:     options.Workflow,
		Inputs:       inputs,
	}, nil
}

func taskFromStatus(status executionmodel.Execution) (*a2a.Task, error) {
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
	case executionmodel.StateCompleted:
		return a2a.TaskStateCompleted
	case executionmodel.StateFailed, executionmodel.StateTimedOut:
		return a2a.TaskStateFailed
	case executionmodel.StateCanceled, executionmodel.StateTerminated:
		return a2a.TaskStateCanceled
	default:
		return a2a.TaskStateWorking
	}
}

func a2aError(err error) error {
	var saved *executionapp.SubmissionError
	if errors.As(err, &saved) {
		return a2a.NewError(a2a.ErrInternalError, saved.Error()).WithDetails(map[string]any{"execution_id": saved.Submission.ExecutionID, "plan_id": saved.Submission.PlanID, "status_url": statusURL(saved.Submission.ExecutionID)})
	}

	switch {
	case errors.Is(err, executionapp.ErrInvalidExecution), errors.Is(err, executionapp.ErrExecutionConflict):
		return fmt.Errorf("%v: %w", err, a2a.ErrInvalidParams)
	case errors.Is(err, executionapp.ErrExecutionNotFound):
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
		Description:        "Run configured durable workflows using ordinary activities and agent steps.",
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
