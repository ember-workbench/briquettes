package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"example.com/software-factory/internal/contracts"
	"github.com/a2aproject/a2a-go/a2a"
	"github.com/a2aproject/a2a-go/a2asrv"
)

// a2aHandler adapts the SDK's typed requests to our application service. It uses
// Temporal as the task authority instead of adding a second, in-memory task store.
// The SDK owns wire parsing, JSON-RPC dispatch, serialization, and protocol errors.
type a2aHandler struct {
	unsupportedA2AMethods
	jobs Jobs
}

var _ a2asrv.RequestHandler = (*a2aHandler)(nil)

func (handler *a2aHandler) OnSendMessage(ctx context.Context, params *a2a.MessageSendParams) (a2a.SendMessageResult, error) {
	job, err := jobFromMessage(params)
	if err != nil {
		return nil, err
	}
	submission, err := handler.jobs.Submit(ctx, job)
	if err != nil {
		return nil, a2aError(err)
	}
	return taskFromStatus(contracts.JobStatus{
		ID:       submission.JobID,
		State:    "running",
		Progress: &contracts.Progress{Stage: "queued"},
	})
}

func (handler *a2aHandler) OnGetTask(ctx context.Context, params *a2a.TaskQueryParams) (*a2a.Task, error) {
	if params == nil {
		return nil, a2a.ErrInvalidParams
	}
	status, err := handler.jobs.Status(ctx, string(params.ID))
	if err != nil {
		return nil, a2aError(err)
	}
	return taskFromStatus(status)
}

func (handler *a2aHandler) OnCancelTask(ctx context.Context, params *a2a.TaskIDParams) (*a2a.Task, error) {
	if params == nil {
		return nil, a2a.ErrInvalidParams
	}
	id := string(params.ID)
	status, err := handler.jobs.Status(ctx, id)
	if err != nil {
		return nil, a2aError(err)
	}
	if status.State != "running" {
		return nil, a2a.ErrTaskNotCancelable
	}
	if err := handler.jobs.Cancel(ctx, id); err != nil {
		return nil, a2aError(err)
	}
	// Temporal cancellation is cooperative. Return the observed state, not a
	// claim that the harness has stopped; subsequent polls report completion.
	return taskFromStatus(status)
}

func jobFromMessage(params *a2a.MessageSendParams) (contracts.Job, error) {
	if params == nil || params.Message == nil || params.Message.ID == "" || params.Message.Role != a2a.MessageRoleUser {
		return contracts.Job{}, fmt.Errorf("a user message with messageId is required: %w", a2a.ErrInvalidParams)
	}
	if params.Config != nil && params.Config.Blocking != nil && *params.Config.Blocking {
		return contracts.Job{}, fmt.Errorf("use blocking:false and poll tasks/get: %w", a2a.ErrInvalidParams)
	}

	var parts []string
	for _, part := range params.Message.Parts {
		if text, ok := part.(a2a.TextPart); ok {
			parts = append(parts, text.Text)
		}
	}
	prompt := strings.Join(parts, "\n")
	var options struct {
		MaxRounds int               `json:"max_rounds"`
		Workflow  string            `json:"workflow"`
		Inputs    map[string]string `json:"inputs"`
	}

	if value, exists := params.Metadata["factory"]; exists {
		encoded, err := json.Marshal(value)
		if err != nil {
			return contracts.Job{}, a2a.ErrInvalidParams
		}
		if err := json.Unmarshal(encoded, &options); err != nil {
			return contracts.Job{}, a2a.ErrInvalidParams
		}
	}
	if strings.TrimSpace(prompt) == "" && len(options.Inputs) == 0 {
		return contracts.Job{}, fmt.Errorf("text or workflow inputs are required: %w", a2a.ErrInvalidParams)
	}
	// Stable IDs make a retransmitted message address the original workflow.
	sum := sha256.Sum256([]byte("factory:" + params.Message.ID))
	return contracts.Job{
		ID:          hex.EncodeToString(sum[:16]),
		MessageText: prompt,
		MaxRounds:   options.MaxRounds,
		Workflow:    options.Workflow,
		Inputs:      options.Inputs,
	}, nil
}

func taskFromStatus(status contracts.JobStatus) (*a2a.Task, error) {
	now := time.Now().UTC()
	task := &a2a.Task{
		ID:        a2a.TaskID(status.ID),
		ContextID: status.ID,
		Status:    a2a.TaskStatus{State: taskState(status.State), Timestamp: &now},
		Metadata:  map[string]any{"factory": status},
	}
	if status.Result != nil || status.ExecutionResult != nil {
		var report []byte
		var err error
		if status.ExecutionResult != nil {
			report, err = json.Marshal(status.ExecutionResult)
		} else {
			report, err = json.Marshal(status.Result)
		}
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
	case "completed":
		return a2a.TaskStateCompleted
	case "failed", "timedout":
		return a2a.TaskStateFailed
	case "canceled", "terminated":
		return a2a.TaskStateCanceled
	default:
		return a2a.TaskStateWorking
	}
}

func a2aError(err error) error {
	switch {
	case errors.Is(err, contracts.ErrInvalidJob):
		return fmt.Errorf("%v: %w", err, a2a.ErrInvalidParams)
	case errors.Is(err, contracts.ErrJobNotFound):
		return a2a.ErrTaskNotFound
	default:
		return fmt.Errorf("%v: %w", err, a2a.ErrInternalError)
	}
}

func agentCard(publicURL string) *a2a.AgentCard {
	return &a2a.AgentCard{
		Name:               "software_factory",
		Description:        "Run configured durable workflows using ordinary activities and agent personas.",
		Version:            "1.0.0",
		ProtocolVersion:    "0.3.0",
		URL:                strings.TrimRight(publicURL, "/") + "/a2a",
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
