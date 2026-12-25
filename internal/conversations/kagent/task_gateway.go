package kagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"maps"
	"strings"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient"
	"github.com/a2aproject/a2a-go/v2/a2asrv"
	ka "github.com/kagent-dev/kagent/go/api/a2a"
	"github.com/kagent-dev/kagent/go/api/client"
	"google.golang.org/grpc/metadata"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/conversations"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const (
	messageIDLimit = 128
	taskPageLimit  = 100
	taskEventLimit = 16 << 20
)

// ContextAuthorizer checks whether a user may read or write a context.
// Authorization must also recognize retained expert membership after rebinding.
type ContextAuthorizer interface {
	AuthorizeContext(context.Context, string, bool) error
}

// TaskGateway authorizes native browser A2A requests against retained bindings.
type TaskGateway struct {
	agents *client.A2AClient
	scope  ContextAuthorizer
}

// NewTaskGateway borrows the gateway and checks scope before connecting to a session.
func NewTaskGateway(agents *client.A2AClient, scope ContextAuthorizer) *TaskGateway {
	return &TaskGateway{agents: agents, scope: scope}
}

// ContextRouteHeader optionally routes retained expert reads without changing IDs.
const ContextRouteHeader = "X-Briquettes-Context-ID"

type taskConnection struct {
	*a2aclient.Client
	contextID string
}

func (c *taskConnection) task(ctx context.Context, r *a2a.GetTaskRequest) (*a2a.Task, error) {
	if r == nil || !conversations.ValidTaskID(string(r.ID)) || r.Tenant != "" {
		return nil, a2a.ErrInvalidParams
	}
	request := *r
	var err error
	request.HistoryLength, err = historyBound(r.HistoryLength)
	if err != nil {
		return nil, err
	}
	task, err := c.GetTask(ctx, &request)
	if err != nil {
		return nil, err
	}
	if task == nil || task.ID != r.ID || task.ContextID != c.contextID {
		return nil, a2a.ErrInvalidAgentResponse
	}
	return boundedTaskHistory(task, request.HistoryLength), nil
}

func (g *TaskGateway) connect(ctx context.Context, id string, write bool) (*taskConnection, error) {
	if err := validateTaskVersion(ctx); err != nil {
		return nil, err
	}
	if call, ok := a2asrv.CallContextFrom(ctx); ok {
		if values, found := call.ServiceParams().Get(ContextRouteHeader); found {
			if len(values) != 1 || id != "" && id != values[0] {
				return nil, a2a.ErrInvalidParams
			}
			id = values[0]
		}
	}
	if !workitems.ValidSessionID(id) {
		return nil, a2a.ErrInvalidParams
	}
	if err := g.scope.AuthorizeContext(ctx, id, write); err != nil {
		return nil, taskProtocolError(err)
	}
	client, err := g.agents.ForSession(ctx, id)
	if err != nil {
		return nil, err
	}
	return &taskConnection{client, id}, nil
}

func validateTaskVersion(ctx context.Context) error {
	if call, ok := a2asrv.CallContextFrom(ctx); ok {
		if versions, found := call.ServiceParams().Get(a2a.SvcParamVersion); found && (len(versions) != 1 || versions[0] != string(a2a.Version)) {
			return a2a.ErrVersionNotSupported
		}
	}
	return nil
}

func (g *TaskGateway) connectForSend(ctx context.Context, r *a2a.SendMessageRequest) (*taskConnection, error) {
	if r == nil || r.Message == nil {
		return nil, a2a.ErrInvalidParams
	}
	return g.connect(ctx, r.Message.ContextID, true)
}

func taskProtocolError(err error) error {
	if errors.Is(err, apperr.ErrNotFound) {
		return a2a.ErrTaskNotFound
	}
	if errors.Is(err, apperr.ErrInvalid) {
		return a2a.ErrUnauthorized
	}
	return err
}

func historyBound(value *int) (*int, error) {
	if value != nil && *value < 0 {
		return nil, a2a.ErrInvalidParams
	}
	bound := conversations.HistoryLength
	if value != nil && *value < bound {
		bound = *value
	}
	return &bound, nil
}

func boundedTaskHistory(task *a2a.Task, length *int) *a2a.Task {
	if task == nil || length == nil || len(task.History) <= *length {
		return task
	}
	copy := *task
	copy.History = task.History[len(task.History)-*length:]
	return &copy
}

// GetTask reads one allowed task using its original identity and bounded history.
func (g *TaskGateway) GetTask(ctx context.Context, r *a2a.GetTaskRequest) (*a2a.Task, error) {
	c, err := g.connect(ctx, "", false)
	if err != nil {
		return nil, err
	}
	defer c.Destroy()
	task, err := c.task(ctx, r)
	if err != nil {
		return nil, err
	}
	event, err := publicTaskEvent(task)
	if err != nil {
		return nil, err
	}
	return event.(*a2a.Task), nil
}

// ListTasks preserves native pagination and filters, checking every returned context.
func (g *TaskGateway) ListTasks(ctx context.Context, r *a2a.ListTasksRequest) (*a2a.ListTasksResponse, error) {
	if r == nil || r.Tenant != "" || r.PageSize < 0 || r.PageSize > taskPageLimit || len(r.PageToken) > conversations.PageTokenLimit {
		return nil, a2a.ErrInvalidParams
	}
	request := *r
	var err error
	request.HistoryLength, err = historyBound(r.HistoryLength)
	if err != nil {
		return nil, err
	}
	c, err := g.connect(ctx, request.ContextID, false)
	if err != nil {
		return nil, err
	}
	defer c.Destroy()
	request.ContextID = c.contextID
	page, err := c.ListTasks(ctx, &request)
	if err != nil {
		return nil, err
	}
	if page == nil || len(page.Tasks) > taskPageLimit {
		return nil, a2a.ErrInvalidAgentResponse
	}
	out := *page
	out.Tasks = make([]*a2a.Task, 0, len(page.Tasks))
	for _, task := range page.Tasks {
		if task == nil || task.ID == "" || task.ContextID != request.ContextID {
			return nil, a2a.ErrInvalidAgentResponse
		}
		event, err := publicTaskEvent(boundedTaskHistory(task, request.HistoryLength))
		if err != nil {
			return nil, err
		}
		out.Tasks = append(out.Tasks, event.(*a2a.Task))
	}
	return &out, nil
}

func (g *TaskGateway) prepare(ctx context.Context, c *taskConnection, r *a2a.SendMessageRequest) (*a2a.SendMessageRequest, error) {
	if r == nil || r.Message == nil || r.Tenant != "" {
		return nil, a2a.ErrInvalidParams
	}
	if !validMessageHeader(r.Message) || !validMessageParts(r.Message.Parts) {
		return nil, a2a.ErrInvalidParams
	}

	request := *r
	message := *r.Message
	message.ContextID = c.contextID
	message.Metadata = maps.Clone(message.Metadata)
	delete(message.Metadata, conversationSpeakerKey)
	if err := validateMessageContinuation(ctx, c, &message); err != nil {
		return nil, err
	}
	configuration, err := sendConfiguration(r.Config)
	if err != nil {
		return nil, err
	}
	request.Message = &message
	request.Config = configuration
	return &request, nil
}

func validMessageHeader(message *a2a.Message) bool {
	return message.ID != "" && len(message.ID) <= messageIDLimit && message.Role == a2a.MessageRoleUser
}

func validMessageParts(parts []*a2a.Part) bool {
	size := 0
	nonblank := false
	for _, part := range parts {
		if part == nil {
			return false
		}
		size += len(part.Text()) + len(part.Raw())
		nonblank = nonblank || partHasContent(part)
	}
	return size <= conversations.TextLimit && nonblank
}

func partHasContent(part *a2a.Part) bool {
	return strings.TrimSpace(part.Text()) != "" || part.Data() != nil || part.URL() != "" || len(part.Raw()) > 0
}

func validateMessageContinuation(ctx context.Context, c *taskConnection, message *a2a.Message) error {
	if message.TaskID == "" {
		return rejectUnsolicitedAnswer(message)
	}
	none := 0
	task, err := c.task(ctx, &a2a.GetTaskRequest{ID: message.TaskID, HistoryLength: &none})
	if err != nil {
		return err
	}
	if task.Status.State.Terminal() {
		return a2a.ErrUnsupportedOperation
	}
	question, err := ka.ParseAskUserRequest(task.Status.Message)
	if err != nil {
		return a2a.ErrInvalidAgentResponse
	}
	if question == nil {
		return rejectUnsolicitedAnswer(message)
	}
	answer, err := ka.ParseAskUserResponse(message)
	if task.Status.State != a2a.TaskStateInputRequired || err != nil || ka.ValidateAskUserResponse(question, answer) != nil {
		return a2a.ErrInvalidParams
	}
	return nil
}

func rejectUnsolicitedAnswer(message *a2a.Message) error {
	if _, declared := message.Metadata[ka.HITLExtensionURI]; declared {
		return a2a.ErrInvalidParams
	}
	return nil
}

func sendConfiguration(config *a2a.SendMessageConfig) (*a2a.SendMessageConfig, error) {
	configuration := a2a.SendMessageConfig{}
	if config != nil {
		configuration = *config
	}
	if configuration.PushConfig != nil {
		return nil, a2a.ErrPushNotificationNotSupported
	}
	var err error
	configuration.HistoryLength, err = historyBound(configuration.HistoryLength)
	if err != nil {
		return nil, err
	}
	return &configuration, nil
}

func validSendEvent(request *a2a.SendMessageRequest, event a2a.Event) error {
	if event == nil {
		return a2a.ErrInvalidAgentResponse
	}
	info := event.TaskInfo()
	if info.ContextID != request.Message.ContextID || request.Message.TaskID != "" && info.TaskID != request.Message.TaskID {
		return a2a.ErrInvalidAgentResponse
	}
	return nil
}

// SendMessage sends once and honors returnImmediately. Blocking waits observe the
// accepted task without retrying a send or tying execution to the caller's lifetime.
func (g *TaskGateway) SendMessage(ctx context.Context, r *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
	ctx = metadata.AppendToOutgoingContext(ctx, a2a.SvcParamExtensions, ka.HITLExtensionURI)
	c, err := g.connectForSend(ctx, r)
	if err != nil {
		return nil, err
	}
	defer c.Destroy()
	request, err := g.prepare(ctx, c, r)
	if err != nil {
		return nil, err
	}
	ctx = logging.Enrich(ctx, slog.String("message_id", request.Message.ID))
	immediate := request.Config.ReturnImmediately
	request.Config.ReturnImmediately = true
	result, err := c.SendMessage(ctx, request)
	if err != nil {
		return nil, err
	}
	if err := validSendEvent(request, result); err != nil {
		return nil, err
	}
	ctx = logging.Enrich(ctx, slog.String(logging.ContextID, result.TaskInfo().ContextID), slog.String(logging.TaskID, string(result.TaskInfo().TaskID)))
	slog.InfoContext(ctx, "foreman message accepted")
	if task, ok := result.(*a2a.Task); ok && !immediate && !pausedTask(task.Status.State) {
		result, err = waitForSend(ctx, c, request, task.ID)
		if err != nil {
			return nil, err
		}
	}
	if task, ok := result.(*a2a.Task); ok {
		result = boundedTaskHistory(task, request.Config.HistoryLength)
	}
	event, err := publicTaskEvent(result)
	if err != nil {
		return nil, err
	}
	if event == nil {
		return nil, a2a.ErrInvalidAgentResponse
	}
	return event.(a2a.SendMessageResult), nil
}

func waitForSend(ctx context.Context, c *taskConnection, request *a2a.SendMessageRequest, id a2a.TaskID) (*a2a.Task, error) {
	for event, err := range c.SubscribeToTask(ctx, &a2a.SubscribeToTaskRequest{ID: id}) {
		if err != nil {
			return nil, err
		}
		if err := validSendEvent(request, event); err != nil {
			return nil, err
		}
		if event.TaskInfo().TaskID != id {
			return nil, a2a.ErrInvalidAgentResponse
		}
		if !pausedTask(sendEventState(event)) {
			continue
		}
		latest, err := c.GetTask(ctx, &a2a.GetTaskRequest{ID: id, HistoryLength: request.Config.HistoryLength})
		if err != nil {
			return nil, err
		}
		if err := validSendEvent(request, latest); err != nil {
			return nil, err
		}
		if latest.ID != id {
			return nil, a2a.ErrInvalidAgentResponse
		}
		if pausedTask(latest.Status.State) {
			return latest, nil
		}
		break
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, a2a.ErrInternalError
}

func sendEventState(event a2a.Event) a2a.TaskState {
	switch event := event.(type) {
	case *a2a.Task:
		return event.Status.State
	case *a2a.TaskStatusUpdateEvent:
		return event.Status.State
	default:
		return a2a.TaskStateUnspecified
	}
}

func pausedTask(state a2a.TaskState) bool {
	return state.Terminal() || state == a2a.TaskStateInputRequired || state == a2a.TaskStateAuthRequired
}

// SubscribeToTask relays native event payloads for an allowed task. Disconnecting
// releases only observation, and all returned content excludes thought parts.
func (g *TaskGateway) SubscribeToTask(ctx context.Context, r *a2a.SubscribeToTaskRequest) iter.Seq2[a2a.Event, error] {
	return func(yield func(a2a.Event, error) bool) {
		if r == nil || r.Tenant != "" {
			yield(nil, a2a.ErrInvalidParams)
			return
		}
		c, err := g.connect(ctx, "", false)
		if err != nil {
			yield(nil, err)
			return
		}
		defer c.Destroy()
		task, err := c.task(ctx, &a2a.GetTaskRequest{ID: r.ID})
		if err != nil {
			yield(nil, err)
			return
		}
		snapshot, err := publicTaskEvent(task)
		if err != nil {
			yield(nil, err)
			return
		}
		if !yield(snapshot, nil) || pausedTask(task.Status.State) {
			return
		}
		for event, err := range c.SubscribeToTask(ctx, r) {
			if err != nil {
				yield(nil, err)
				return
			}
			if event == nil || event.TaskInfo().TaskID != task.ID || event.TaskInfo().ContextID != task.ContextID {
				yield(nil, a2a.ErrInvalidAgentResponse)
				return
			}
			public, err := publicTaskEvent(event)
			if err != nil {
				yield(nil, err)
				return
			}
			if public != nil && !yield(public, nil) {
				return
			}
		}
	}
}

// SendStreamingMessage forwards a standard streaming send without a local task store.
func (g *TaskGateway) SendStreamingMessage(ctx context.Context, r *a2a.SendMessageRequest) iter.Seq2[a2a.Event, error] {
	return func(yield func(a2a.Event, error) bool) {
		ctx = metadata.AppendToOutgoingContext(ctx, a2a.SvcParamExtensions, ka.HITLExtensionURI)
		c, err := g.connectForSend(ctx, r)
		if err != nil {
			yield(nil, err)
			return
		}
		defer c.Destroy()
		request, err := g.prepare(ctx, c, r)
		if err != nil {
			yield(nil, err)
			return
		}

		taskID := request.Message.TaskID
		for event, err := range c.SendStreamingMessage(ctx, request) {
			if err != nil {
				yield(nil, err)
				return
			}
			if err := validSendEvent(request, event); err != nil {
				yield(nil, err)
				return
			}
			info := event.TaskInfo()
			if taskID != "" && info.TaskID != taskID {
				yield(nil, a2a.ErrInvalidAgentResponse)
				return
			}
			if taskID == "" {
				taskID = info.TaskID
			}
			public, err := publicTaskEvent(event)
			if err != nil {
				yield(nil, err)
				return
			}
			if public != nil && !yield(public, nil) {
				return
			}
		}
	}
}

// CancelTask requests cancellation of one writable task, independently of work-item cleanup.
func (g *TaskGateway) CancelTask(ctx context.Context, r *a2a.CancelTaskRequest) (*a2a.Task, error) {
	if r == nil || r.Tenant != "" {
		return nil, a2a.ErrInvalidParams
	}
	c, err := g.connect(ctx, "", true)
	if err != nil {
		return nil, err
	}
	defer c.Destroy()
	task, err := c.task(ctx, &a2a.GetTaskRequest{ID: r.ID})
	if err != nil {
		return nil, err
	}
	result, err := c.CancelTask(ctx, r)
	if err != nil {
		return nil, err
	}
	if result == nil || result.ID != task.ID || result.ContextID != task.ContextID {
		return nil, a2a.ErrInvalidAgentResponse
	}
	public, err := publicTaskEvent(result)
	if err != nil {
		return nil, err
	}
	return public.(*a2a.Task), nil
}

// GetTaskPushConfig reports that Briquettes's browser endpoint does not expose push destinations.
func (*TaskGateway) GetTaskPushConfig(context.Context, *a2a.GetTaskPushConfigRequest) (*a2a.PushConfig, error) {
	return nil, a2a.ErrPushNotificationNotSupported
}

// ListTaskPushConfigs reports that push destinations are not exposed to users.
func (*TaskGateway) ListTaskPushConfigs(context.Context, *a2a.ListTaskPushConfigRequest) (*a2a.ListTaskPushConfigResponse, error) {
	return nil, a2a.ErrPushNotificationNotSupported
}

// CreateTaskPushConfig reports that users cannot register provider callbacks.
func (*TaskGateway) CreateTaskPushConfig(context.Context, *a2a.PushConfig) (*a2a.PushConfig, error) {
	return nil, a2a.ErrPushNotificationNotSupported
}

// DeleteTaskPushConfig reports that users cannot mutate provider callbacks.
func (*TaskGateway) DeleteTaskPushConfig(context.Context, *a2a.DeleteTaskPushConfigRequest) error {
	return a2a.ErrPushNotificationNotSupported
}

// GetExtendedAgentCard reports that there is no separate authenticated card.
func (*TaskGateway) GetExtendedAgentCard(context.Context, *a2a.GetExtendedAgentCardRequest) (*a2a.AgentCard, error) {
	return nil, a2a.ErrExtendedCardNotConfigured
}

// publicTaskEvent copies native wire values, omitting thoughts and Briquettes notices.
// A standalone internal notice returns nil so streaming callers can skip it.
// The native receive budget and this encoded event budget bound memory use.
func publicTaskEvent(event a2a.Event) (a2a.Event, error) {
	body, err := json.Marshal(a2a.StreamResponse{Event: event})
	if err != nil {
		return nil, err
	}
	if len(body) > taskEventLimit {
		return nil, fmt.Errorf("task event exceeds output budget: %w", a2a.ErrInvalidAgentResponse)
	}
	var copy a2a.StreamResponse
	if err := json.Unmarshal(body, &copy); err != nil {
		return nil, err
	}
	switch e := copy.Event.(type) {
	case *a2a.Task:
		filterPublicTask(e)
	case *a2a.Message:
		if filterPublicMessage(e) == nil {
			return nil, nil
		}
	case *a2a.TaskStatusUpdateEvent:
		e.Status.Message = filterPublicMessage(e.Status.Message)
	case *a2a.TaskArtifactUpdateEvent:
		if e.Artifact == nil {
			return nil, a2a.ErrInvalidAgentResponse
		}
		e.Artifact.Parts = publicContentParts(e.Artifact.Parts)
	}
	return copy.Event, nil
}

func filterPublicTask(task *a2a.Task) {
	history := make([]*a2a.Message, 0, len(task.History))
	for _, message := range task.History {
		if visible := filterPublicMessage(message); visible != nil {
			history = append(history, visible)
		}
	}
	task.History = history
	task.Status.Message = filterPublicMessage(task.Status.Message)
	for _, artifact := range task.Artifacts {
		if artifact != nil {
			artifact.Parts = publicContentParts(artifact.Parts)
		}
	}
}

func filterPublicMessage(message *a2a.Message) *a2a.Message {
	if message == nil || internalNotice(message) {
		return nil
	}
	message.Parts = publicContentParts(message.Parts)
	return message
}

func publicContentParts(values a2a.ContentParts) a2a.ContentParts {
	out := make(a2a.ContentParts, 0, len(values))
	for _, part := range values {
		if part != nil && !ka.IsThought(part) {
			out = append(out, part)
		}
	}
	return out
}
