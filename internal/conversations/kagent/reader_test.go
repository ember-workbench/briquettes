package kagent

import (
	"context"
	"fmt"
	"iter"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	ka "github.com/kagent-dev/kagent/go/api/a2a"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/ember-workbench/briquettes/internal/apperr"
	provider "github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/tests/fixtures/kagenttest"
)

func TestConversationErrorPreservesCancellationAndCause(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want error
	}{
		{name: "canceled context", err: fmt.Errorf("read session: %w", context.Canceled), want: context.Canceled},
		{name: "expired context", err: fmt.Errorf("read session: %w", context.DeadlineExceeded), want: context.DeadlineExceeded},
		{name: "canceled RPC", err: status.Error(codes.Canceled, "subscription canceled"), want: context.Canceled},
		{name: "expired RPC", err: status.Error(codes.DeadlineExceeded, "session read timed out"), want: context.DeadlineExceeded},
		{name: "unavailable RPC", err: status.Error(codes.Unavailable, "gateway unavailable"), want: apperr.ErrUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := conversationError(tc.err)
			require.ErrorIs(t, err, tc.want)
			require.ErrorIs(t, err, tc.err, "provider cause must remain inspectable")
		})
	}
}

func TestConversationHistoryActiveContentFallbackRespectsCancellation(t *testing.T) {
	for _, name := range []string{"unavailable content", "canceled request"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			stub := &kagenttest.Agent{
				List: func(r *a2a.ListTasksRequest) (*a2a.ListTasksResponse, error) {
					if r.Status == a2a.TaskStateAuthRequired {
						return &a2a.ListTasksResponse{Tasks: []*a2a.Task{{ID: "pending", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateAuthRequired}}}}, nil
					}
					return &a2a.ListTasksResponse{}, nil
				},
				ReadTask: func(*a2a.GetTaskRequest) (*a2a.Task, error) {
					if name == "canceled request" {
						cancel()
					}
					return nil, a2a.ErrInternalError
				},
			}
			client, err := provider.NewConnections(kagenttest.Serve(t, stub))
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, client.Close()) })
			reader := NewReader(client.Sessions(), client.A2A())
			page, err := reader.History(ctx, "session-1", "")
			if name == "canceled request" {
				require.ErrorIs(t, err, context.Canceled)
			} else {
				require.NoError(t, err)
				require.Len(t, page.ActiveTasks, 1)
				require.Equal(t, "pending", page.ActiveTasks[0].ID)
				require.Equal(t, "auth_required", page.ActiveTasks[0].Status)
			}
		})
	}
}

func TestConversationTaskProjectionExcludesThoughtAndPreservesIdentity(t *testing.T) {
	thought := a2a.NewTextPart("private reasoning")
	thought.Metadata = map[string]any{ka.ThoughtMetadataKey: true}
	input := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("Build this"))
	input.ID = "message-1"
	answer := a2a.NewMessage(a2a.MessageRoleAgent, thought, a2a.NewTextPart("Ready for review"))
	answer.ID = "answer-1"
	stamp := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	ka.SetTimelinePosition(input, stamp)
	raw := &a2a.Task{ID: "task-1", ContextID: "conversation-1", Status: a2a.TaskStatus{State: a2a.TaskStateInputRequired, Message: answer}, History: []*a2a.Message{input, answer}}
	got, err := conversationTask(raw)
	require.NoError(t, err)
	require.Equal(t, "task-1", got.ID)
	require.Equal(t, "conversation-1", got.ContextID)
	require.Equal(t, "input_required", got.Status)
	require.Len(t, got.Entries, 2)
	require.Equal(t, "message-1", got.Entries[0].ID)
	require.Equal(t, "user", got.Entries[0].Role)
	require.Equal(t, "Ready for review", got.Entries[1].Text)
	require.Equal(t, stamp, *got.Entries[0].CreatedAt)
}
func TestConversationProjectionBoundsOutput(t *testing.T) {
	got, err := conversationTask(&a2a.Task{ID: "task-1", ContextID: "conversation-1", History: []*a2a.Message{a2a.NewMessage(a2a.MessageRoleAgent, a2a.NewTextPart(strings.Repeat("x", (16<<20)+1)))}})
	require.NoError(t, err)
	require.True(t, got.ContentTruncated)
	require.Len(t, got.Entries[0].Text, 16<<20)
}

func TestConversationHistoryStartsAtLatestDespiteAscendingProvider(t *testing.T) {
	all := []*a2a.Task{}
	for i := 1; i <= 31; i++ {
		all = append(all, &a2a.Task{ID: a2a.TaskID(fmt.Sprintf("task-%d", i)), ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateCompleted}, History: []*a2a.Message{a2a.NewMessage(a2a.MessageRoleAgent, a2a.NewTextPart(strings.Repeat("x", 40<<10)))}})
	}
	all[0].Status.State = a2a.TaskStateInputRequired
	stub := &kagenttest.Agent{List: func(r *a2a.ListTasksRequest) (*a2a.ListTasksResponse, error) {
		if r.Status != "" {
			filtered := []*a2a.Task{}
			for _, task := range all {
				if task.Status.State == r.Status {
					filtered = append(filtered, task)
				}
			}
			return &a2a.ListTasksResponse{Tasks: filtered}, nil
		}
		require.Equal(t, 0, *r.HistoryLength)
		require.False(t, r.IncludeArtifacts)
		if r.PageToken == "page-2" {
			return &a2a.ListTasksResponse{Tasks: all[30:]}, nil
		}
		return &a2a.ListTasksResponse{Tasks: all[:30], NextPageToken: "page-2"}, nil
	}, ReadTask: func(r *a2a.GetTaskRequest) (*a2a.Task, error) {
		for _, task := range all {
			if task.ID == r.ID {
				return task, nil
			}
		}
		return nil, a2a.ErrTaskNotFound
	}}
	client, err := provider.NewConnections(kagenttest.Serve(t, stub))
	require.NoError(t, err)
	defer client.Close()
	reader := NewReader(client.Sessions(), client.A2A())
	page, err := reader.History(t.Context(), "session-1", "")
	require.NoError(t, err)
	require.Len(t, page.Tasks, 30)
	require.Equal(t, "task-2", page.Tasks[0].ID)
	require.Equal(t, "task-31", page.Tasks[29].ID)
	require.NotEmpty(t, page.NextPageToken)
	require.NotEmpty(t, page.RefreshPageToken)
	require.Len(t, page.ActiveTasks, 1)
	require.Equal(t, "task-1", page.ActiveTasks[0].ID)
	require.False(t, page.Tasks[0].ContentTruncated)
	require.Len(t, page.Tasks[0].Entries[0].Text, 40<<10)
	require.False(t, page.ActiveTasks[0].ContentTruncated)
	require.Len(t, page.ActiveTasks[0].Entries[0].Text, 40<<10)
	older, err := reader.History(t.Context(), "session-1", page.NextPageToken)
	require.NoError(t, err)
	require.Len(t, older.Tasks, 1)
	require.Equal(t, "task-1", older.Tasks[0].ID)
	task, err := reader.TaskView(t.Context(), "session-1", "task-31")
	require.NoError(t, err)
	require.False(t, task.ContentTruncated)
	require.Len(t, task.Entries[0].Text, 40<<10)
}

func TestConversationSeparatesToolActivityFromVisibleAnswer(t *testing.T) {
	message := a2a.NewMessage(a2a.MessageRoleAgent, ka.NewToolResultPart("call-1", "br_get_work_item", map[string]any{"status": "open"}), a2a.NewTextPart("The work is open."))
	message.ID = "answer-1"
	task, err := conversationTask(&a2a.Task{ID: "task-1", ContextID: "owner", History: []*a2a.Message{message}})
	require.NoError(t, err)
	require.Len(t, task.Entries, 2)
	require.Equal(t, "tool", task.Entries[0].Kind)
	require.Equal(t, "message", task.Entries[1].Kind)
	require.Equal(t, "The work is open.", task.Entries[1].Text)
}

type contextAuthorization func(context.Context, string, bool) error

func (f contextAuthorization) AuthorizeContext(ctx context.Context, id string, write bool) error {
	return f(ctx, id, write)
}

func TestConversationObservationUsesNativeSubscriptionAndReleasesIt(t *testing.T) {
	stopped := make(chan struct{})
	thought := a2a.NewTextPart("private reasoning")
	thought.Metadata = map[string]any{ka.ThoughtMetadataKey: true}
	visible := a2a.NewMessage(a2a.MessageRoleAgent, thought, a2a.NewTextPart("Visible history"))
	notice := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("Sandbox ready"))
	notice.Metadata = map[string]any{conversationSpeakerKey: "system"}
	stub := &kagenttest.Agent{Task: &a2a.Task{ID: "task-1", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}, History: []*a2a.Message{notice, visible}}, Observe: func(ctx context.Context, r *a2a.SubscribeToTaskRequest) iter.Seq2[a2a.Event, error] {
		require.Equal(t, a2a.TaskID("task-1"), r.ID)
		return func(yield func(a2a.Event, error) bool) {
			defer close(stopped)
			yield(&a2a.TaskArtifactUpdateEvent{TaskID: r.ID, ContextID: "session-1", Artifact: &a2a.Artifact{ID: "answer", Parts: []*a2a.Part{thought, a2a.NewTextPart("Native payload")}}}, nil)
			<-ctx.Done()
		}
	}}
	client, err := provider.NewConnections(kagenttest.Serve(t, stub))
	require.NoError(t, err)
	defer client.Close()
	gateway := NewTaskGateway(client.A2A(), contextAuthorization(func(context.Context, string, bool) error { return nil }))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	for event, err := range gateway.SubscribeToTask(routedTestContext(ctx, "session-1"), &a2a.SubscribeToTaskRequest{ID: "task-1"}) {
		require.NoError(t, err)
		if snapshot, ok := event.(*a2a.Task); ok {
			require.Len(t, snapshot.History, 1)
			require.Len(t, snapshot.History[0].Parts, 1)
			require.Equal(t, "Visible history", snapshot.History[0].Parts[0].Text())
		}
		if artifact, ok := event.(*a2a.TaskArtifactUpdateEvent); ok {
			require.Len(t, artifact.Artifact.Parts, 1)
			require.Equal(t, "Native payload", artifact.Artifact.Parts[0].Text())
			cancel()
			break
		}
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("native subscription was not canceled")
	}
}

func TestConversationMergesInterleavedTimelineCollections(t *testing.T) {
	stamp := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	first := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("First"))
	first.ID = "first"
	ka.SetTimelinePosition(first, stamp)
	follow := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("Follow-up"))
	follow.ID = "follow"
	ka.SetTimelinePosition(follow, stamp.Add(2*time.Second))
	artifact := &a2a.Artifact{ID: "answer", Parts: []*a2a.Part{a2a.NewTextPart("Answer")}}
	ka.SetTimelinePosition(artifact, stamp.Add(time.Second))
	got, err := conversationTask(&a2a.Task{ID: "task-1", ContextID: "owner", History: []*a2a.Message{first, follow}, Artifacts: []*a2a.Artifact{artifact}})
	require.NoError(t, err)
	require.Equal(t, "Answer", got.Entries[1].Text)
	require.Equal(t, "Follow-up", got.Entries[2].Text)
}

func TestNativeQuestionReplyUsesCorrelatedHITLExtension(t *testing.T) {
	question := a2a.NewMessage(a2a.MessageRoleAgent, a2a.NewTextPart("Choose delivery"))
	require.NoError(t, ka.AttachHITL(question, ka.AskUserRequest{Type: ka.HITLTypeAskUserRequest, ID: "question-1", Questions: []ka.HITLQuestion{{Question: "Ship it?", Choices: []string{"Yes", "No"}}}}))
	pending := &a2a.Task{ID: "task-1", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateInputRequired, Message: question}}
	stub := &kagenttest.Agent{Task: pending, Send: func(ctx context.Context, r *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
		answer, err := ka.ParseAskUserResponse(r.Message)
		require.NoError(t, err)
		require.Equal(t, "question-1", answer.ID)
		require.Equal(t, []string{"Yes"}, answer.Answers[0].Answer)
		headers, _ := metadata.FromIncomingContext(ctx)
		require.Contains(t, headers.Get(a2a.SvcParamExtensions), ka.HITLExtensionURI)
		return &a2a.Task{ID: "task-1", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}}, nil
	}}
	client, err := provider.NewConnections(kagenttest.Serve(t, stub))
	require.NoError(t, err)
	defer client.Close()
	projected, err := NewReader(client.Sessions(), client.A2A()).TaskView(t.Context(), "session-1", "task-1")
	require.NoError(t, err)
	require.Equal(t, "question-1", projected.Question.ID)
	gateway := NewTaskGateway(client.A2A(), contextAuthorization(func(context.Context, string, bool) error { return nil }))
	reply := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("Yes"))
	reply.ID = "answer-message"
	reply.TaskID = "task-1"
	reply.ContextID = "session-1"
	require.NoError(t, ka.AttachHITL(reply, ka.AskUserResponse{Type: ka.HITLTypeAskUserResponse, ID: "question-1", Answers: []ka.AskUserAnswer{{Answer: []string{"Yes"}}}}))
	_, err = gateway.SendMessage(t.Context(), &a2a.SendMessageRequest{Message: reply, Config: &a2a.SendMessageConfig{ReturnImmediately: true}})
	require.NoError(t, err)
}

func TestTaskGatewayHonorsReturnModeAndKeepsCancellationSeparate(t *testing.T) {
	for _, endState := range []a2a.TaskState{a2a.TaskStateCompleted, a2a.TaskStateInputRequired, a2a.TaskStateAuthRequired} {
		for _, immediate := range []bool{true, false} {
			t.Run(string(endState)+fmt.Sprint(immediate), func(t *testing.T) {
				var completed atomic.Bool
				var subscriptions atomic.Int32
				var sends atomic.Int32
				stub := &kagenttest.Agent{
					Send: func(_ context.Context, r *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
						sends.Add(1)
						require.True(t, r.Config.ReturnImmediately)
						return &a2a.Task{ID: "accepted-task", ContextID: "context-1", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}}, nil
					},
					ReadTask: func(r *a2a.GetTaskRequest) (*a2a.Task, error) {
						state := a2a.TaskStateWorking
						if completed.Load() {
							state = endState
						}
						return &a2a.Task{ID: r.ID, ContextID: "context-1", Status: a2a.TaskStatus{State: state}}, nil
					},
					Observe: func(context.Context, *a2a.SubscribeToTaskRequest) iter.Seq2[a2a.Event, error] {
						return func(yield func(a2a.Event, error) bool) {
							subscriptions.Add(1)
							completed.Store(true)
							yield(&a2a.TaskStatusUpdateEvent{TaskID: "accepted-task", ContextID: "context-1", Status: a2a.TaskStatus{State: endState}}, nil)
						}
					},
					Cancel: func(_ context.Context, r *a2a.CancelTaskRequest) (*a2a.Task, error) {
						return &a2a.Task{ID: r.ID, ContextID: "context-1", Status: a2a.TaskStatus{State: a2a.TaskStateCanceled}}, nil
					},
				}
				client, err := provider.NewConnections(kagenttest.Serve(t, stub))
				require.NoError(t, err)
				defer client.Close()
				gateway := NewTaskGateway(client.A2A(), contextAuthorization(func(context.Context, string, bool) error { return nil }))
				message := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("Start without a session helper"))
				message.ID = "input-1"
				message.ContextID = "context-1"
				result, err := gateway.SendMessage(t.Context(), &a2a.SendMessageRequest{Message: message, Config: &a2a.SendMessageConfig{ReturnImmediately: immediate}})
				require.NoError(t, err)
				require.Equal(t, a2a.TaskID("accepted-task"), result.(*a2a.Task).ID)
				require.Equal(t, int32(1), sends.Load())
				if immediate {
					require.Equal(t, a2a.TaskStateWorking, result.(*a2a.Task).Status.State)
					require.Zero(t, subscriptions.Load())
				} else {
					require.Equal(t, endState, result.(*a2a.Task).Status.State)
					require.Equal(t, int32(1), subscriptions.Load())
				}
				canceled, err := gateway.CancelTask(routedTestContext(t.Context(), "context-1"), &a2a.CancelTaskRequest{ID: "accepted-task"})
				require.NoError(t, err)
				require.Equal(t, a2a.TaskStateCanceled, canceled.Status.State)
				gateway = NewTaskGateway(client.A2A(), contextAuthorization(func(_ context.Context, _ string, write bool) error {
					if write {
						return apperr.ErrInvalid
					}
					return nil
				}))
				message.ContextID = "context-1"
				_, err = gateway.SendMessage(t.Context(), &a2a.SendMessageRequest{Message: message, Config: &a2a.SendMessageConfig{ReturnImmediately: true}})
				require.ErrorIs(t, err, a2a.ErrUnauthorized)
				_, err = gateway.CancelTask(routedTestContext(t.Context(), "context-1"), &a2a.CancelTaskRequest{ID: "accepted-task"})
				require.ErrorIs(t, err, a2a.ErrUnauthorized)
				require.Equal(t, int32(1), sends.Load())
			})
		}
	}

}

func TestTaskGatewayValidatesDecodedInputBeforeDispatch(t *testing.T) {
	gateway := TaskGateway{}
	for _, value := range []string{"", " ", strings.Repeat("é", 524289)} {
		message := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart(value))
		message.ID = "message-1"
		_, err := gateway.prepare(t.Context(), &taskConnection{contextID: "context-1"}, &a2a.SendMessageRequest{Message: message})
		require.ErrorIs(t, err, a2a.ErrInvalidParams)
	}
	for _, value := range []string{strings.Repeat("x", 1048576), strings.Repeat("é", 524288)} {
		message := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart(value))
		message.ID = "message-1"
		_, err := gateway.prepare(t.Context(), &taskConnection{contextID: "context-1"}, &a2a.SendMessageRequest{Message: message})
		require.NoError(t, err)
	}
}
