package kagent

import (
	"context"
	"iter"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2agrpc/v1"
	"github.com/a2aproject/a2a-go/v2/a2asrv"
	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	"github.com/ember-workbench/briquettes/internal/config"
)

type wireAgent struct {
	readTask func(*a2a.GetTaskRequest) (*a2a.Task, error)
	stream   func(context.Context, *a2a.SendMessageRequest) iter.Seq2[a2a.Event, error]
	observe  func(context.Context, *a2a.SubscribeToTaskRequest) iter.Seq2[a2a.Event, error]
	a2asrv.RequestHandler
	apiv1.UnimplementedSessionServiceServer
	list   func(*a2a.ListTasksRequest) (*a2a.ListTasksResponse, error)
	send   func(context.Context, *a2a.SendMessageRequest) (a2a.SendMessageResult, error)
	task   *a2a.Task
	get    func(*a2a.GetTaskRequest)
	cancel func(context.Context, *a2a.CancelTaskRequest) (*a2a.Task, error)
}

func (s *wireAgent) SendMessage(ctx context.Context, r *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
	return s.send(ctx, r)
}
func (s *wireAgent) GetTask(_ context.Context, r *a2a.GetTaskRequest) (*a2a.Task, error) {
	if s.readTask != nil {
		return s.readTask(r)
	}
	if s.get != nil {
		s.get(r)
	}
	return s.task, nil
}
func (s *wireAgent) GetExtendedAgentCard(context.Context, *a2a.GetExtendedAgentCardRequest) (*a2a.AgentCard, error) {
	return &a2a.AgentCard{Name: "review", Version: "1", DefaultInputModes: []string{"text/plain"}, DefaultOutputModes: []string{"application/json"}, Description: "Summarizes supplied context.", SupportedInterfaces: []*a2a.AgentInterface{a2a.NewAgentInterface("http://agent", a2a.TransportProtocolGRPC)}, Capabilities: a2a.AgentCapabilities{PushNotifications: true}}, nil
}
func wireServer(t *testing.T, stub *wireAgent) string {
	t.Helper()
	grpcServer := grpc.NewServer()
	a2agrpc.NewHandler(stub).RegisterWith(grpcServer)
	apiv1.RegisterSessionServiceServer(grpcServer, stub)
	card := &a2a.AgentCard{Name: "review", Version: "1", Description: "Summarizes supplied context.", Capabilities: a2a.AgentCapabilities{PushNotifications: true}, Skills: []a2a.AgentSkill{}}
	httpServer := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor == 2 {
			grpcServer.ServeHTTP(w, r)
			return
		}
		if r.URL.Path != "/agents/briquettes/review/.well-known/agent-card.json" {
			http.NotFound(w, r)
			return
		}
		a2asrv.NewStaticAgentCardHandler(card).ServeHTTP(w, r)
	}))
	httpServer.Config.Protocols = new(http.Protocols)
	httpServer.Config.Protocols.SetHTTP1(true)
	httpServer.Config.Protocols.SetUnencryptedHTTP2(true)
	httpServer.Start()
	t.Cleanup(func() { grpcServer.Stop(); httpServer.Close() })
	return httpServer.URL
}

func TestCompletedTaskWithoutAnswerReturnsError(t *testing.T) {
	c, err := New(wireServer(t, &wireAgent{task: &a2a.Task{ID: "task-1", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateCompleted}}}))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, err = c.Task(t.Context(), TaskRequest{Target: config.AgentRef{Namespace: "briquettes", Name: "review"}, Ref: TaskRef{TaskID: "task-1", SessionID: "session-1"}})
	if err == nil {
		t.Fatal("completed task without structured report accepted")
	}
}

func TestOfficialClientUsesA2AV1ImmediateReturnWithoutCallback(t *testing.T) {
	var sends atomic.Int32
	stub := &wireAgent{send: func(ctx context.Context, r *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
		sends.Add(1)
		headers, _ := metadata.FromIncomingContext(ctx)
		if len(headers.Get("a2a-version")) != 1 || headers.Get("a2a-version")[0] != "1.0" {
			t.Errorf("version=%v", headers.Get("a2a-version"))
		}
		if r.Tenant != "briquettes/review" || !r.Config.ReturnImmediately || r.Config.PushConfig != nil || r.Message.ID != "invocation-1" || r.Message.ContextID != "existing-session" {
			t.Errorf("unexpected request: %+v", r)
		}
		return &a2a.Task{ID: "task-1", ContextID: "existing-session", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}}, nil
	}}
	c, err := New(wireServer(t, stub))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	target := config.AgentRef{Namespace: "briquettes", Name: "review"}
	ref, err := c.Send(t.Context(), SendRequest{Target: target, MessageID: "invocation-1", Message: "Task", SessionID: "existing-session"})
	if err != nil || ref.TaskID != "task-1" || sends.Load() != 1 {
		t.Fatalf("ref=%+v err=%v calls=%d", ref, err, sends.Load())
	}
}
func TestSendDoesNotRetryUncertainResponse(t *testing.T) {
	var calls atomic.Int32
	c, err := New(wireServer(t, &wireAgent{send: func(context.Context, *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
		calls.Add(1)
		return nil, a2a.ErrInternalError
	}}))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, err = c.Send(t.Context(), SendRequest{Target: config.AgentRef{Namespace: "ns", Name: "agent"}, MessageID: "i-1", Message: "Task"})
	if err == nil || calls.Load() != 1 {
		t.Fatalf("err=%v calls=%d", err, calls.Load())
	}
}

func TestOfficialClientReturnsOrdinaryAnswerForApplicationValidation(t *testing.T) {
	for _, answer := range []string{`{"summary":"Report"}`, "Not JSON"} {
		t.Run(answer, func(t *testing.T) {
			task := &a2a.Task{ID: "task-1", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateCompleted}, Artifacts: []*a2a.Artifact{{ID: "answer", Parts: []*a2a.Part{a2a.NewTextPart(answer)}}}}
			c, err := New(wireServer(t, &wireAgent{task: task}))
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			result, err := c.Task(t.Context(), TaskRequest{Target: config.AgentRef{Namespace: "briquettes", Name: "review"}, Ref: TaskRef{TaskID: "task-1", SessionID: "session-1"}})
			if err != nil || result.Status != "completed" || string(result.Result) != answer {
				t.Fatalf("result=%+v err=%v", result, err)
			}
		})
	}
}

func TestSendRegistersResponseWebhook(t *testing.T) {
	const webhook = "https://briquettes.example/api/work-items/item-1/tasks/message-1/responses"
	stub := &wireAgent{send: func(_ context.Context, r *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
		require.NotNil(t, r.Config)
		require.True(t, r.Config.ReturnImmediately)
		require.NotNil(t, r.Config.PushConfig)
		require.Equal(t, webhook, r.Config.PushConfig.URL)
		return &a2a.Task{ID: "task-1", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}}, nil
	}}
	c, err := New(wireServer(t, stub))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, err = c.Send(t.Context(), SendRequest{Target: config.AgentRef{Namespace: "ns", Name: "agent"}, MessageID: "message-1", Message: "hello", ResponseWebhookURL: webhook})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTaskStatusAndReferenceIsolation(t *testing.T) {
	for _, tc := range []struct {
		state a2a.TaskState
		want  string
	}{
		{a2a.TaskStateSubmitted, "pending"}, {a2a.TaskStateWorking, "pending"},
		{a2a.TaskStateFailed, "failed"}, {a2a.TaskStateCanceled, "canceled"},
		{a2a.TaskStateRejected, "rejected"}, {a2a.TaskStateInputRequired, "needs_input"},
		{a2a.TaskStateAuthRequired, "needs_authentication"},
	} {
		t.Run(tc.want+string(tc.state), func(t *testing.T) {
			c, err := New(wireServer(t, &wireAgent{task: &a2a.Task{ID: "task-1", ContextID: "session-1", Status: a2a.TaskStatus{State: tc.state}}}))
			require.NoError(t, err)
			defer c.Close()
			request := TaskRequest{Target: config.AgentRef{Namespace: "team", Name: "spec"}, Ref: TaskRef{TaskID: "task-1", SessionID: "session-1"}}
			result, err := c.Task(t.Context(), request)
			require.NoError(t, err)
			require.Equal(t, tc.want, result.Status)
			request.Ref.TaskID = "other-task"
			_, err = c.Task(t.Context(), request)
			require.Error(t, err)
			request.Ref = TaskRef{TaskID: "task-1", SessionID: "other-session"}
			_, err = c.Task(t.Context(), request)
			require.Error(t, err)
		})
	}
}

func TestResponseReadLimitsTaskHistory(t *testing.T) {
	stub := &wireAgent{task: &a2a.Task{ID: "task-1", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}}, get: func(r *a2a.GetTaskRequest) {
		if r.HistoryLength == nil || *r.HistoryLength != 1 {
			t.Errorf("expected one history message, got %v", r.HistoryLength)
		}
	}}
	c, err := New(wireServer(t, stub))
	require.NoError(t, err)
	defer c.Close()
	result, err := c.Task(t.Context(), TaskRequest{Target: config.AgentRef{Namespace: "team", Name: "spec"}, Ref: TaskRef{TaskID: "task-1", SessionID: "session-1"}})
	require.NoError(t, err)
	require.Equal(t, "pending", result.Status)
}

func TestTargetedContinuationUsesBothNativeIDsAndRejectsTerminalTasks(t *testing.T) {
	for _, state := range []a2a.TaskState{a2a.TaskStateUnspecified, a2a.TaskStateInputRequired, a2a.TaskStateCompleted, a2a.TaskStateFailed, a2a.TaskStateCanceled, a2a.TaskStateRejected} {
		t.Run(string(state), func(t *testing.T) {
			var sends int
			stub := &wireAgent{task: &a2a.Task{ID: "task-1", ContextID: "session-1", Status: a2a.TaskStatus{State: state}}, send: func(_ context.Context, r *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
				sends++
				require.Equal(t, a2a.TaskID("task-1"), r.Message.TaskID)
				require.Equal(t, "session-1", r.Message.ContextID)
				return &a2a.Task{ID: "task-1", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}}, nil
			}}
			c, err := New(wireServer(t, stub))
			require.NoError(t, err)
			defer c.Close()
			_, err = c.Send(t.Context(), SendRequest{Target: config.AgentRef{Namespace: "team", Name: "spec"}, TaskID: "task-1", SessionID: "session-1", MessageID: "reply-1", Message: "Use main"})
			if state.Terminal() || state == a2a.TaskStateUnspecified {
				require.Error(t, err)
				require.Zero(t, sends)
			} else {
				require.NoError(t, err)
				require.Equal(t, 1, sends)
			}
		})
	}
}

func (s *wireAgent) CancelTask(ctx context.Context, r *a2a.CancelTaskRequest) (*a2a.Task, error) {
	return s.cancel(ctx, r)
}

func TestCancelStopsActiveTaskAndSkipsTerminalTask(t *testing.T) {
	for _, state := range []a2a.TaskState{a2a.TaskStateWorking, a2a.TaskStateCompleted, a2a.TaskStateCanceled} {
		t.Run(string(state), func(t *testing.T) {
			calls := 0
			stub := &wireAgent{task: &a2a.Task{ID: "task-1", ContextID: "session-1", Status: a2a.TaskStatus{State: state}}}
			stub.cancel = func(_ context.Context, r *a2a.CancelTaskRequest) (*a2a.Task, error) {
				calls++
				require.Equal(t, a2a.TaskID("task-1"), r.ID)
				return &a2a.Task{ID: "task-1", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateCanceled}}, nil
			}
			c, err := New(wireServer(t, stub))
			require.NoError(t, err)
			defer c.Close()
			require.NoError(t, c.CancelRequests(t.Context(), "item-1", "session-1"))
			if state == a2a.TaskStateWorking {
				require.Equal(t, 1, calls)
			} else {
				require.Zero(t, calls)
			}
		})
	}
}

func TestCancelValidatesTaskIdentityAndProviderOutcome(t *testing.T) {
	for _, tc := range []struct {
		name, session        string
		cancelErr            error
		responseState        a2a.TaskState
		finishesDuringCancel bool
		wantErr              bool
	}{
		{name: "wrong conversation", session: "other", wantErr: true},
		{name: "provider failure", session: "session-1", cancelErr: a2a.ErrInternalError, wantErr: true},
		{name: "still active", session: "session-1", responseState: a2a.TaskStateWorking, wantErr: true},
		{name: "finished during cancel", session: "session-1", cancelErr: a2a.ErrTaskNotCancelable, finishesDuringCancel: true},
		{name: "refuses cancellation", session: "session-1", cancelErr: a2a.ErrTaskNotCancelable, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			stub := &wireAgent{task: &a2a.Task{ID: "task-1", ContextID: tc.session, Status: a2a.TaskStatus{State: a2a.TaskStateWorking}}}
			stub.get = func(r *a2a.GetTaskRequest) {
				require.NotNil(t, r.HistoryLength)
				require.Zero(t, *r.HistoryLength)
			}
			stub.cancel = func(context.Context, *a2a.CancelTaskRequest) (*a2a.Task, error) {
				calls++
				if tc.finishesDuringCancel {
					stub.task.Status.State = a2a.TaskStateCompleted
				}
				return &a2a.Task{ID: "task-1", ContextID: "session-1", Status: a2a.TaskStatus{State: tc.responseState}}, tc.cancelErr
			}
			c, err := New(wireServer(t, stub))
			require.NoError(t, err)
			defer c.Close()
			err = c.CancelRequests(t.Context(), "item-1", "session-1")
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			if tc.session == "other" {
				require.Zero(t, calls)
			}
		})
	}
}

func (s *wireAgent) GetSession(_ context.Context, r *apiv1.GetSessionRequest) (*apiv1.GetSessionResponse, error) {
	return &apiv1.GetSessionResponse{Session: &apiv1.Session{Id: r.SessionId, Agent: &apiv1.AgentProvenance{Ref: &apiv1.ResourceReference{Namespace: "briquettes", Name: "review"}}}}, nil
}
func (s *wireAgent) ListTasks(_ context.Context, r *a2a.ListTasksRequest) (*a2a.ListTasksResponse, error) {
	if s.list != nil {
		return s.list(r)
	}
	tasks := []*a2a.Task{}
	if s.task != nil {
		tasks = append(tasks, s.task)
	}
	return &a2a.ListTasksResponse{Tasks: tasks}, nil
}

func TestCancelRequestsPaginatesAndContinuesAfterTaskFailure(t *testing.T) {
	listed := []string{}
	canceled := []string{}
	stub := &wireAgent{}
	stub.list = func(r *a2a.ListTasksRequest) (*a2a.ListTasksResponse, error) {
		require.Equal(t, "session-1", r.ContextID)
		require.NotNil(t, r.HistoryLength)
		require.Zero(t, *r.HistoryLength)
		require.False(t, r.IncludeArtifacts)
		require.Equal(t, 100, r.PageSize)
		listed = append(listed, r.PageToken)
		tasks := []*a2a.Task{{ID: "broken", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}}}
		token := "next"
		if r.PageToken == "next" {
			tasks = []*a2a.Task{{ID: "done", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateCompleted}}, {ID: "paused", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateInputRequired}}}
			token = ""
		}
		return &a2a.ListTasksResponse{Tasks: tasks, NextPageToken: token}, nil
	}
	stub.cancel = func(_ context.Context, r *a2a.CancelTaskRequest) (*a2a.Task, error) {
		canceled = append(canceled, string(r.ID))
		if r.ID == "broken" {
			return nil, a2a.ErrInternalError
		}
		return &a2a.Task{ID: r.ID, ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateCanceled}}, nil
	}
	c, err := New(wireServer(t, stub))
	require.NoError(t, err)
	defer c.Close()
	require.Error(t, c.CancelRequests(t.Context(), "item-1", "session-1"))
	require.Equal(t, []string{"", "next"}, listed)
	require.Equal(t, []string{"broken", "paused"}, canceled)
}

func TestCancelRequestsSlowTasksDoNotBlockHealthyTasks(t *testing.T) {
	healthy := make(chan struct{})
	stub := &wireAgent{}
	stub.list = func(*a2a.ListTasksRequest) (*a2a.ListTasksResponse, error) {
		return &a2a.ListTasksResponse{Tasks: []*a2a.Task{
			{ID: "slow-1", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}},
			{ID: "slow-2", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}},
			{ID: "healthy", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}},
		}}, nil
	}
	stub.cancel = func(ctx context.Context, r *a2a.CancelTaskRequest) (*a2a.Task, error) {
		if r.ID == "healthy" {
			close(healthy)
		} else {
			select {
			case <-healthy:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return &a2a.Task{ID: r.ID, ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateCanceled}}, nil
	}
	c, err := New(wireServer(t, stub))
	require.NoError(t, err)
	defer c.Close()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	require.NoError(t, c.CancelRequests(ctx, "item-1", "session-1"))
	select {
	case <-healthy:
	default:
		t.Fatal("healthy task was never canceled")
	}
}

func (s *wireAgent) SubscribeToTask(ctx context.Context, r *a2a.SubscribeToTaskRequest) iter.Seq2[a2a.Event, error] {
	if s.observe != nil {
		return s.observe(ctx, r)
	}
	return func(yield func(a2a.Event, error) bool) { yield(nil, a2a.ErrUnsupportedOperation) }
}

func (s *wireAgent) SendStreamingMessage(ctx context.Context, r *a2a.SendMessageRequest) iter.Seq2[a2a.Event, error] {
	return s.stream(ctx, r)
}
