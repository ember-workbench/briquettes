package kagent

import (
	"context"
	"iter"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2asrv"
	ka "github.com/kagent-dev/kagent/go/api/a2a"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/apperr"
	provider "github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/tests/fixtures/kagenttest"
)

func TestPublicTaskEventsOmitPrivateContentWithoutMutatingProvider(t *testing.T) {
	thought := a2a.NewTextPart("private reasoning")
	thought.Metadata = map[string]any{ka.ThoughtMetadataKey: true}
	notice := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("Sandbox ready"))
	notice.Metadata = map[string]any{conversationSpeakerKey: "system"}
	visible := a2a.NewMessage(a2a.MessageRoleAgent, thought, a2a.NewTextPart("Visible answer"))
	raw := &a2a.Task{ID: "task-1", ContextID: "context-1", History: []*a2a.Message{notice, visible}, Status: a2a.TaskStatus{State: a2a.TaskStateWorking, Message: notice}, Artifacts: []*a2a.Artifact{{ID: "answer", Parts: a2a.ContentParts{thought, a2a.NewTextPart("Artifact")}}}}
	public, err := publicTaskEvent(raw)
	require.NoError(t, err)
	task := public.(*a2a.Task)
	require.Len(t, task.History, 1)
	require.Len(t, task.History[0].Parts, 1)
	require.Equal(t, "Visible answer", task.History[0].Parts[0].Text())
	require.Len(t, task.Artifacts[0].Parts, 1)
	require.Nil(t, task.Status.Message)
	require.Equal(t, a2a.TaskStateWorking, task.Status.State)
	require.Len(t, raw.History, 2)
	require.Len(t, visible.Parts, 2)
	for _, event := range []a2a.Event{notice, &a2a.TaskStatusUpdateEvent{TaskID: raw.ID, ContextID: raw.ContextID, Status: raw.Status}, &a2a.TaskArtifactUpdateEvent{TaskID: raw.ID, ContextID: raw.ContextID, Artifact: raw.Artifacts[0]}} {
		public, err := publicTaskEvent(event)
		require.NoError(t, err)
		switch value := public.(type) {
		case *a2a.TaskStatusUpdateEvent:
			require.Nil(t, value.Status.Message)
		case *a2a.TaskArtifactUpdateEvent:
			require.Len(t, value.Artifact.Parts, 1)
		default:
			require.Nil(t, public)
		}
	}
	_, err = publicTaskEvent(&a2a.TaskArtifactUpdateEvent{TaskID: raw.ID, ContextID: raw.ContextID, Artifact: &a2a.Artifact{ID: "huge", Parts: a2a.ContentParts{a2a.NewTextPart(strings.Repeat("x", 16<<20))}}})
	require.ErrorIs(t, err, a2a.ErrInvalidAgentResponse)
}

func TestTaskGatewayRejectsInvalidContinuationsBeforeDispatch(t *testing.T) {
	for _, name := range []string{"missing answer", "wrong question", "stale answer", "malformed answer", "question outside pause", "terminal task"} {
		t.Run(name, func(t *testing.T) {
			question := a2a.NewMessage(a2a.MessageRoleAgent, a2a.NewTextPart("Choose"))
			require.NoError(t, ka.AttachHITL(question, ka.AskUserRequest{Type: ka.HITLTypeAskUserRequest, ID: "question-1", Questions: []ka.HITLQuestion{{Question: "Ship?", Choices: []string{"Yes", "No"}}}}))
			task := &a2a.Task{ID: "task-1", ContextID: "context-1", Status: a2a.TaskStatus{State: a2a.TaskStateInputRequired, Message: question}}
			reply := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("Yes"))
			reply.TaskID = task.ID
			reply.ID = "msg:reply"
			if name != "missing answer" {
				id := "question-1"
				if name == "wrong question" {
					id = "other"
				}
				require.NoError(t, ka.AttachHITL(reply, ka.AskUserResponse{Type: ka.HITLTypeAskUserResponse, ID: id, Answers: []ka.AskUserAnswer{{Answer: []string{"Yes"}}}}))
			}
			if name == "stale answer" || name == "malformed answer" {
				task.Status.Message = nil
			}
			if name == "malformed answer" {
				reply.Metadata[ka.HITLExtensionURI] = map[string]any{"type": ka.HITLTypeAskUserResponse, "answers": 42}
			}
			if name == "question outside pause" {
				task.Status.State = a2a.TaskStateWorking
			}
			expected := a2a.ErrInvalidParams
			if name == "terminal task" {
				task.Status.State = a2a.TaskStateCompleted
				expected = a2a.ErrUnsupportedOperation
			}
			var sends atomic.Int32
			stub := &kagenttest.Agent{Task: task, Send: func(context.Context, *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
				sends.Add(1)
				return task, nil
			}}
			client, err := provider.NewConnections(kagenttest.Serve(t, stub))
			require.NoError(t, err)
			defer client.Close()
			gateway := NewTaskGateway(client.A2A(), contextAuthorization(func(context.Context, string, bool) error { return nil }))
			_, err = gateway.SendMessage(routedTestContext(t.Context(), task.ContextID), &a2a.SendMessageRequest{Message: reply, Config: &a2a.SendMessageConfig{ReturnImmediately: true}})
			require.ErrorIs(t, err, expected)
			require.Zero(t, sends.Load())
		})
	}
}

func TestTaskGatewayAcceptsOpaqueRequiredMessageIDs(t *testing.T) {
	gateway := TaskGateway{}
	for _, id := range []string{"msg:1", "message/opaque", "", strings.Repeat("x", 129)} {
		message := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("Start"))
		message.ID = id
		_, err := gateway.prepare(t.Context(), &taskConnection{contextID: "context-1"}, &a2a.SendMessageRequest{Message: message})
		if id == "" || len(id) > 128 {
			require.ErrorIs(t, err, a2a.ErrInvalidParams)
		} else {
			require.NoError(t, err)
		}
	}
}

func TestTaskGatewayStreamingSendPreservesIdentityAndScope(t *testing.T) {
	for _, name := range []string{"native events", "changed task", "readonly route"} {
		t.Run(name, func(t *testing.T) {
			var sends atomic.Int32
			stub := &kagenttest.Agent{Stream: func(context.Context, *a2a.SendMessageRequest) iter.Seq2[a2a.Event, error] {
				return func(yield func(a2a.Event, error) bool) {
					sends.Add(1)
					if !yield(&a2a.Task{ID: "task-1", ContextID: "context-1", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}}, nil) {
						return
					}
					id := a2a.TaskID("task-1")
					if name == "changed task" {
						id = "task-2"
					}
					if !yield(&a2a.TaskArtifactUpdateEvent{TaskID: id, ContextID: "context-1", Artifact: &a2a.Artifact{ID: "answer", Parts: a2a.ContentParts{a2a.NewTextPart("Answer")}}}, nil) {
						return
					}
					yield(&a2a.TaskStatusUpdateEvent{TaskID: id, ContextID: "context-1", Status: a2a.TaskStatus{State: a2a.TaskStateCompleted}}, nil)
				}
			}}
			client, err := provider.NewConnections(kagenttest.Serve(t, stub))
			require.NoError(t, err)
			defer client.Close()
			var checks int
			gateway := NewTaskGateway(client.A2A(), contextAuthorization(func(_ context.Context, id string, write bool) error {
				checks++
				require.Equal(t, "context-1", id)
				require.True(t, write)
				if name == "readonly route" && write {
					return apperr.ErrInvalid
				}
				return nil
			}))
			ctx := t.Context()
			if name == "readonly route" {
				params := a2asrv.NewServiceParams(map[string][]string{ContextRouteHeader: {"context-1"}})
				ctx, _ = a2asrv.NewCallContext(ctx, params)
			}
			message := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("Start"))
			message.ID = "msg:1"
			message.ContextID = "context-1"
			count := 0
			var resultErr error
			for event, err := range gateway.SendStreamingMessage(ctx, &a2a.SendMessageRequest{Message: message}) {
				if err != nil {
					resultErr = err
					break
				}
				count++
				require.Equal(t, a2a.TaskID("task-1"), event.TaskInfo().TaskID)
				require.Equal(t, "context-1", event.TaskInfo().ContextID)
			}
			require.Equal(t, 1, checks)
			switch name {
			case "native events":
				require.NoError(t, resultErr)
				require.Equal(t, 3, count)
			case "changed task":
				require.ErrorIs(t, resultErr, a2a.ErrInvalidAgentResponse)
				require.Equal(t, 1, count)
			case "readonly route":
				require.ErrorIs(t, resultErr, a2a.ErrUnauthorized)
				require.Zero(t, sends.Load())
				_, err := gateway.SendMessage(ctx, &a2a.SendMessageRequest{Message: message})
				require.ErrorIs(t, err, a2a.ErrUnauthorized)
				require.Zero(t, sends.Load())
			}
		})
	}
}

func routedTestContext(ctx context.Context, id string) context.Context {
	ctx, _ = a2asrv.NewCallContext(ctx, a2asrv.NewServiceParams(map[string][]string{ContextRouteHeader: {id}}))
	return ctx
}
