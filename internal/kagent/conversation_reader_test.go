package kagent

import (
	"context"
	"fmt"
	"iter"
	"strings"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	ka "github.com/kagent-dev/kagent/go/api/a2a"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/ember-workbench/briquettes/internal/conversations"
	"github.com/ember-workbench/briquettes/internal/workitems"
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
		{name: "unavailable RPC", err: status.Error(codes.Unavailable, "gateway unavailable"), want: workitems.ErrUnavailable},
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
			stub := &wireAgent{
				list: func(r *a2a.ListTasksRequest) (*a2a.ListTasksResponse, error) {
					if r.Status == a2a.TaskStateAuthRequired {
						return &a2a.ListTasksResponse{Tasks: []*a2a.Task{{ID: "pending", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateAuthRequired}}}}, nil
					}
					return &a2a.ListTasksResponse{}, nil
				},
				readTask: func(*a2a.GetTaskRequest) (*a2a.Task, error) {
					if name == "canceled request" {
						cancel()
					}
					return nil, a2a.ErrInternalError
				},
			}
			client, err := New(wireServer(t, stub))
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, client.Close()) })
			provider := ConversationProvider{Client: client}
			page, err := provider.History(ctx, "session-1", "")
			if name == "canceled request" {
				require.ErrorIs(t, err, context.Canceled)
			} else {
				require.NoError(t, err)
				require.Len(t, page.ActiveMessages, 1)
				require.Equal(t, "pending", page.ActiveMessages[0].ID)
				require.Equal(t, "auth_required", page.ActiveMessages[0].Status)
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
	require.Equal(t, "conversation-1", got.ConversationID)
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
	stub := &wireAgent{list: func(r *a2a.ListTasksRequest) (*a2a.ListTasksResponse, error) {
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
	}, readTask: func(r *a2a.GetTaskRequest) (*a2a.Task, error) {
		for _, task := range all {
			if task.ID == r.ID {
				return task, nil
			}
		}
		return nil, a2a.ErrTaskNotFound
	}}
	client, err := New(wireServer(t, stub))
	require.NoError(t, err)
	defer client.Close()
	provider := ConversationProvider{Client: client}
	page, err := provider.History(t.Context(), "session-1", "")
	require.NoError(t, err)
	require.Len(t, page.Messages, 30)
	require.Equal(t, "task-2", page.Messages[0].ID)
	require.Equal(t, "task-31", page.Messages[29].ID)
	require.NotEmpty(t, page.NextPageToken)
	require.NotEmpty(t, page.RefreshPageToken)
	require.Len(t, page.ActiveMessages, 1)
	require.Equal(t, "task-1", page.ActiveMessages[0].ID)
	require.False(t, page.Messages[0].ContentTruncated)
	require.Len(t, page.Messages[0].Entries[0].Text, 40<<10)
	require.False(t, page.ActiveMessages[0].ContentTruncated)
	require.Len(t, page.ActiveMessages[0].Entries[0].Text, 40<<10)
	older, err := provider.History(t.Context(), "session-1", page.NextPageToken)
	require.NoError(t, err)
	require.Len(t, older.Messages, 1)
	require.Equal(t, "task-1", older.Messages[0].ID)
	task, err := provider.Message(t.Context(), "session-1", "task-31")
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

func TestConversationObservationUsesNativeSubscriptionAndReleasesIt(t *testing.T) {
	stopped := make(chan struct{})
	stub := &wireAgent{observe: func(ctx context.Context, r *a2a.SubscribeToTaskRequest) iter.Seq2[a2a.Event, error] {
		require.Equal(t, "task-1", string(r.ID))
		return func(yield func(a2a.Event, error) bool) {
			defer close(stopped)
			yield(&a2a.TaskStatusUpdateEvent{TaskID: "task-1", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}}, nil)
			<-ctx.Done()
		}
	}}
	client, err := New(wireServer(t, stub))
	require.NoError(t, err)
	defer client.Close()
	provider := ConversationProvider{Client: client}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err = provider.Observe(ctx, "session-1", "task-1", func(event conversations.Event) error {
		require.Equal(t, "task-1", event.MessageID)
		require.Equal(t, "status", event.Kind)
		cancel()
		return context.Canceled
	})
	require.Error(t, err)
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
	stub := &wireAgent{task: pending, send: func(ctx context.Context, r *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
		answer, err := ka.ParseAskUserResponse(r.Message)
		require.NoError(t, err)
		require.Equal(t, "question-1", answer.ID)
		require.Equal(t, []string{"Yes"}, answer.Answers[0].Answer)
		headers, _ := metadata.FromIncomingContext(ctx)
		require.Contains(t, headers.Get(a2a.SvcParamExtensions), ka.HITLExtensionURI)
		return &a2a.Task{ID: "task-1", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}}, nil
	}}
	client, err := New(wireServer(t, stub))
	require.NoError(t, err)
	defer client.Close()
	provider := ConversationProvider{Client: client}
	projected, err := provider.Message(t.Context(), "session-1", "task-1")
	require.NoError(t, err)
	require.Equal(t, "question-1", projected.Question.ID)
	_, err = provider.Send(t.Context(), "session-1", conversations.SendRequest{RequestID: "answer-message", ReplyTo: "task-1", Text: "Yes", Answer: &conversations.QuestionAnswer{QuestionID: "question-1", Answers: [][]string{{"Yes"}}}})
	require.NoError(t, err)
}
