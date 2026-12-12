package kagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"strings"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient"
	"github.com/a2aproject/a2a-go/v2/a2asrv"
	ka "github.com/kagent-dev/kagent/go/api/a2a"
	"google.golang.org/grpc/metadata"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/conversations"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const (
	messageIDLimit = 128
	taskPageLimit  = 100
	taskEventLimit = 16 << 20
)

// ContextAuthorizer checks whether an operator may read or write a context.
// Authorization must also recognize retained expert membership after rebinding.
type ContextAuthorizer interface {
	AuthorizeContext(context.Context, string, bool) error
}

// TaskGateway exposes the configured foreman's native A2A operations. Client and
// Scope are caller-owned. Provider execution survives the observation connection;
// the gateway creates no second task store or identity namespace.
type TaskGateway struct {
	Client  *Client
	Foreman config.AgentRef
	Scope   ContextAuthorizer
}

// ContextRouteHeader optionally routes retained expert reads without changing IDs.
const ContextRouteHeader = "X-Briquettes-Context-ID"

func routedContext(ctx context.Context) string {
	if call, ok := a2asrv.CallContextFrom(ctx); ok {
		if values, found := call.ServiceParams().Get(ContextRouteHeader); found && len(values) > 0 {
			return values[0]
		}
	}
	return ""
}

func (g *TaskGateway) connect(ctx context.Context) (*a2aclient.Client, error) {
	if call, ok := a2asrv.CallContextFrom(ctx); ok {
		if versions, found := call.ServiceParams().Get(a2a.SvcParamVersion); found && (len(versions) != 1 || versions[0] != string(a2a.Version)) {
			return nil, a2a.ErrVersionNotSupported
		}
	}
	if id := routedContext(ctx); id != "" {
		if err := g.authorize(ctx, id, false); err != nil {
			return nil, err
		}
		return g.Client.gateway.A2A.ForSession(ctx, id)
	}
	return g.Client.connect(ctx, g.Foreman)
}

func taskProtocolError(err error) error {
	if errors.Is(err, workitems.ErrNotFound) {
		return a2a.ErrTaskNotFound
	}
	if errors.Is(err, workitems.ErrInvalid) {
		return a2a.ErrUnauthorized
	}
	return err
}

func (g *TaskGateway) authorize(ctx context.Context, id string, write bool) error {
	if !workitems.ValidID(id) {
		return a2a.ErrInvalidParams
	}
	return taskProtocolError(g.Scope.AuthorizeContext(ctx, id, write))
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

func (g *TaskGateway) task(ctx context.Context, c *a2aclient.Client, r *a2a.GetTaskRequest, write bool) (*a2a.Task, error) {
	if r == nil || !workitems.ValidID(string(r.ID)) || r.Tenant != "" {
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
	if task == nil || task.ID != r.ID || routedContext(ctx) != "" && task.ContextID != routedContext(ctx) {
		return nil, a2a.ErrInvalidAgentResponse
	}
	ctx = logging.Enrich(ctx, slog.String(logging.ContextID, task.ContextID), slog.String(taskIDLogKey, string(task.ID)))
	if err := g.authorize(ctx, task.ContextID, write); err != nil {
		return nil, err
	}
	return boundedTaskHistory(task, request.HistoryLength), nil
}

// GetTask reads one allowed task using its original identity and bounded history.
func (g *TaskGateway) GetTask(ctx context.Context, r *a2a.GetTaskRequest) (*a2a.Task, error) {
	c, err := g.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer c.Destroy()
	task, err := g.task(ctx, c, r, false)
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
	if route := routedContext(ctx); route != "" {
		if request.ContextID != "" && request.ContextID != route {
			return nil, a2a.ErrInvalidParams
		}
		request.ContextID = route
	}
	if request.ContextID != "" {
		if err := g.authorize(ctx, request.ContextID, false); err != nil {
			return nil, err
		}
	}
	var err error
	request.HistoryLength, err = historyBound(r.HistoryLength)
	if err != nil {
		return nil, err
	}
	c, err := g.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer c.Destroy()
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
		if task == nil || task.ID == "" || request.ContextID != "" && task.ContextID != request.ContextID {
			return nil, a2a.ErrInvalidAgentResponse
		}
		if err := g.authorize(ctx, task.ContextID, false); err != nil {
			return nil, err
		}
		event, err := publicTaskEvent(boundedTaskHistory(task, request.HistoryLength))
		if err != nil {
			return nil, err
		}
		out.Tasks = append(out.Tasks, event.(*a2a.Task))
	}
	return &out, nil
}

func (g *TaskGateway) prepare(ctx context.Context, c *a2aclient.Client, r *a2a.SendMessageRequest) (*a2a.SendMessageRequest, error) {
	if r == nil || r.Message == nil || r.Tenant != "" || (r.Message.ID == "" || len(r.Message.ID) > messageIDLimit) || r.Message.Role != a2a.MessageRoleUser || len(r.Message.Parts) == 0 {
		return nil, a2a.ErrInvalidParams
	}
	request := *r
	message := *r.Message
	request.Message = &message
	if route := routedContext(ctx); route != "" {
		if message.ContextID != "" && message.ContextID != route {
			return nil, a2a.ErrInvalidParams
		}
		message.ContextID = route
	}
	if message.Metadata != nil {
		message.Metadata = make(map[string]any, len(r.Message.Metadata))
		for k, v := range r.Message.Metadata {
			if k != conversationSpeakerKey {
				message.Metadata[k] = v
			}
		}
	}
	size := 0
	nonblank := false
	for _, part := range message.Parts {
		if part == nil {
			return nil, a2a.ErrInvalidParams
		}
		size += len(part.Text()) + len(part.Raw())
		nonblank = nonblank || strings.TrimSpace(part.Text()) != "" || part.Data() != nil || part.URL() != "" || len(part.Raw()) > 0
	}
	if size > conversations.TextLimit || !nonblank {
		return nil, a2a.ErrInvalidParams
	}
	if message.TaskID != "" {
		none := 0
		task, err := g.task(ctx, c, &a2a.GetTaskRequest{ID: message.TaskID, HistoryLength: &none}, true)
		if err != nil {
			return nil, err
		}
		if message.ContextID != "" && message.ContextID != task.ContextID {
			return nil, a2a.ErrInvalidParams
		}
		if task.Status.State.Terminal() {
			return nil, a2a.ErrUnsupportedOperation
		}
		message.ContextID = task.ContextID
		question, err := ka.ParseAskUserRequest(task.Status.Message)
		if err != nil {
			return nil, a2a.ErrInvalidAgentResponse
		}
		if question != nil {
			answer, err := ka.ParseAskUserResponse(&message)
			if task.Status.State != a2a.TaskStateInputRequired || err != nil || ka.ValidateAskUserResponse(question, answer) != nil {
				return nil, a2a.ErrInvalidParams
			}
		} else if _, declared := message.Metadata[ka.HITLExtensionURI]; declared {
			return nil, a2a.ErrInvalidParams
		}
	} else if _, declared := message.Metadata[ka.HITLExtensionURI]; declared {
		return nil, a2a.ErrInvalidParams
	} else if message.ContextID != "" {
		if err := g.authorize(ctx, message.ContextID, true); err != nil {
			return nil, err
		}
	}
	configuration := a2a.SendMessageConfig{}
	if r.Config != nil {
		configuration = *r.Config
	}
	if configuration.PushConfig != nil {
		return nil, a2a.ErrPushNotificationNotSupported
	}
	var err error
	configuration.HistoryLength, err = historyBound(configuration.HistoryLength)
	if err != nil {
		return nil, err
	}
	request.Config = &configuration
	return &request, nil
}

func validSendEvent(request *a2a.SendMessageRequest, event a2a.Event) error {
	if event == nil {
		return a2a.ErrInvalidAgentResponse
	}
	info := event.TaskInfo()
	if info.ContextID == "" || request.Message.ContextID != "" && info.ContextID != request.Message.ContextID || request.Message.TaskID != "" && info.TaskID != request.Message.TaskID {
		return a2a.ErrInvalidAgentResponse
	}
	return nil
}

// SendMessage sends once and honors returnImmediately. Blocking waits observe the
// accepted task without retrying a send or tying execution to the caller's lifetime.
func (g *TaskGateway) SendMessage(ctx context.Context, r *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
	ctx = metadata.AppendToOutgoingContext(ctx, a2a.SvcParamExtensions, ka.HITLExtensionURI)
	c, err := g.connect(ctx)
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
	ctx = logging.Enrich(ctx, slog.String(logging.ContextID, result.TaskInfo().ContextID), slog.String(taskIDLogKey, string(result.TaskInfo().TaskID)))
	slog.InfoContext(ctx, "foreman message accepted")
	if err := g.authorize(ctx, result.TaskInfo().ContextID, true); err != nil {
		return nil, err
	}
	if task, ok := result.(*a2a.Task); ok && !immediate && !pausedTask(task.Status.State) {
		for event, err := range c.SubscribeToTask(ctx, &a2a.SubscribeToTaskRequest{ID: task.ID}) {
			if err != nil {
				return nil, err
			}
			if err := validSendEvent(request, event); err != nil {
				return nil, err
			}
			if event.TaskInfo().TaskID != task.ID {
				return nil, a2a.ErrInvalidAgentResponse
			}
			state := a2a.TaskStateUnspecified
			switch e := event.(type) {
			case *a2a.Task:
				state = e.Status.State
			case *a2a.TaskStatusUpdateEvent:
				state = e.Status.State
			}
			if pausedTask(state) {
				latest, err := c.GetTask(ctx, &a2a.GetTaskRequest{ID: task.ID, HistoryLength: request.Config.HistoryLength})
				if err != nil {
					return nil, err
				}
				if err := validSendEvent(request, latest); err != nil {
					return nil, err
				}
				if latest.ID != task.ID {
					return nil, a2a.ErrInvalidAgentResponse
				}
				result = latest
				break
			}
		}
		if !pausedTask(result.(*a2a.Task).Status.State) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return nil, a2a.ErrInternalError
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
		c, err := g.connect(ctx)
		if err != nil {
			yield(nil, err)
			return
		}
		defer c.Destroy()
		task, err := g.task(ctx, c, &a2a.GetTaskRequest{ID: r.ID}, false)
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
		c, err := g.connect(ctx)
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
		contextID := request.Message.ContextID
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
			if contextID != "" && info.ContextID != contextID || taskID != "" && info.TaskID != taskID {
				yield(nil, a2a.ErrInvalidAgentResponse)
				return
			}
			if contextID == "" {
				if err := g.authorize(ctx, info.ContextID, true); err != nil {
					yield(nil, err)
					return
				}
				contextID = info.ContextID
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
	c, err := g.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer c.Destroy()
	task, err := g.task(ctx, c, &a2a.GetTaskRequest{ID: r.ID}, true)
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

// GetTaskPushConfig reports that Briquettes's operator endpoint does not expose push destinations.
func (*TaskGateway) GetTaskPushConfig(context.Context, *a2a.GetTaskPushConfigRequest) (*a2a.PushConfig, error) {
	return nil, a2a.ErrPushNotificationNotSupported
}

// ListTaskPushConfigs reports that push destinations are not exposed to operators.
func (*TaskGateway) ListTaskPushConfigs(context.Context, *a2a.ListTaskPushConfigRequest) (*a2a.ListTaskPushConfigResponse, error) {
	return nil, a2a.ErrPushNotificationNotSupported
}

// CreateTaskPushConfig reports that operators cannot register provider callbacks.
func (*TaskGateway) CreateTaskPushConfig(context.Context, *a2a.PushConfig) (*a2a.PushConfig, error) {
	return nil, a2a.ErrPushNotificationNotSupported
}

// DeleteTaskPushConfig reports that operators cannot mutate provider callbacks.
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
	parts := func(values a2a.ContentParts) a2a.ContentParts {
		out := make(a2a.ContentParts, 0, len(values))
		for _, p := range values {
			if p != nil && !ka.IsThought(p) {
				out = append(out, p)
			}
		}
		return out
	}
	message := func(m *a2a.Message) *a2a.Message {
		if internalNotice(m) {
			return nil
		}
		if m != nil {
			m.Parts = parts(m.Parts)
		}
		return m
	}
	switch e := copy.Event.(type) {
	case *a2a.Task:
		history := make([]*a2a.Message, 0, len(e.History))
		for _, m := range e.History {
			if visible := message(m); visible != nil {
				history = append(history, visible)
			}
		}
		e.History = history
		e.Status.Message = message(e.Status.Message)
		for _, a := range e.Artifacts {
			if a != nil {
				a.Parts = parts(a.Parts)
			}
		}
	case *a2a.Message:
		if message(e) == nil {
			return nil, nil
		}
	case *a2a.TaskStatusUpdateEvent:
		e.Status.Message = message(e.Status.Message)
	case *a2a.TaskArtifactUpdateEvent:
		if e.Artifact == nil {
			return nil, a2a.ErrInvalidAgentResponse
		}
		e.Artifact.Parts = parts(e.Artifact.Parts)
	}
	return copy.Event, nil
}
