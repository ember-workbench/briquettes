package kagent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2agrpc/v1"
	"github.com/a2aproject/a2a-go/v2/a2asrv"
	"github.com/ember-workbench/briquettes/internal/config"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

type wireAgent struct {
	a2asrv.RequestHandler
	send func(context.Context, *a2a.SendMessageRequest) (a2a.SendMessageResult, error)
	task *a2a.Task
}

func (s *wireAgent) SendMessage(ctx context.Context, r *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
	return s.send(ctx, r)
}
func (s *wireAgent) GetTask(context.Context, *a2a.GetTaskRequest) (*a2a.Task, error) {
	return s.task, nil
}
func (s *wireAgent) GetExtendedAgentCard(context.Context, *a2a.GetExtendedAgentCardRequest) (*a2a.AgentCard, error) {
	return &a2a.AgentCard{Name: "researcher", Version: "1", DefaultInputModes: []string{"text/plain"}, DefaultOutputModes: []string{"application/json"}, Description: "Summarizes supplied context.", SupportedInterfaces: []*a2a.AgentInterface{a2a.NewAgentInterface("http://agent", a2a.TransportProtocolGRPC)}, Capabilities: a2a.AgentCapabilities{PushNotifications: true}}, nil
}
func wireServer(t *testing.T, stub *wireAgent) string {
	t.Helper()
	grpcServer := grpc.NewServer()
	a2agrpc.NewHandler(stub).RegisterWith(grpcServer)
	card := &a2a.AgentCard{Name: "researcher", Version: "1", Description: "Summarizes supplied context.", Capabilities: a2a.AgentCapabilities{PushNotifications: true}, Skills: []a2a.AgentSkill{}}
	httpServer := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor == 2 {
			grpcServer.ServeHTTP(w, r)
			return
		}
		if r.URL.Path != "/agents/briquettes/researcher/.well-known/agent-card.json" {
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

func TestMissingCardAndMalformedTaskReportReturnErrors(t *testing.T) {
	c, err := New(wireServer(t, &wireAgent{task: &a2a.Task{ID: "task-1", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateCompleted}}}))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Card(t.Context(), "missing", config.AgentRef{Namespace: "briquettes", Name: "missing"}); err == nil {
		t.Fatal("missing card accepted")
	}
	_, err = c.Task(t.Context(), TaskRequest{Target: config.AgentRef{Namespace: "briquettes", Name: "researcher"}, Ref: TaskRef{TaskID: "task-1", ContextID: "session-1"}})
	if err == nil {
		t.Fatal("completed task without structured report accepted")
	}
}

func TestOfficialClientUsesA2AV1ImmediateReturnAndCallback(t *testing.T) {
	var sends atomic.Int32
	stub := &wireAgent{send: func(ctx context.Context, r *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
		sends.Add(1)
		headers, _ := metadata.FromIncomingContext(ctx)
		if len(headers.Get("a2a-version")) != 1 || headers.Get("a2a-version")[0] != "1.0" {
			t.Errorf("version=%v", headers.Get("a2a-version"))
		}
		if r.Tenant != "briquettes/researcher" || !r.Config.ReturnImmediately || r.Config.PushConfig.URL != "http://briquettes/callback" || r.Message.ID != "invocation-1" || r.Message.ContextID != "existing-session" {
			t.Errorf("unexpected request: %+v", r)
		}
		return &a2a.Task{ID: "task-1", ContextID: "existing-session", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}}, nil
	}}
	c, err := New(wireServer(t, stub))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	target := config.AgentRef{Namespace: "briquettes", Name: "researcher"}
	option, err := c.Card(t.Context(), "researcher", target)
	if err != nil || option.Name != "researcher" || option.Description != "Summarizes supplied context." {
		t.Fatalf("option=%+v err=%v", option, err)
	}
	ref, err := c.Send(t.Context(), SendRequest{Target: target, InvocationID: "invocation-1", Message: "Task", ContextID: "existing-session", CallbackURL: "http://briquettes/callback"})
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
	_, err = c.Send(t.Context(), SendRequest{Target: config.AgentRef{Namespace: "ns", Name: "agent"}, InvocationID: "i-1", Message: "Task", CallbackURL: "http://briquettes/callback"})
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
			result, err := c.Task(t.Context(), TaskRequest{Target: config.AgentRef{Namespace: "briquettes", Name: "researcher"}, Ref: TaskRef{TaskID: "task-1", ContextID: "session-1"}})
			if err != nil || !result.Done || string(result.Result) != answer {
				t.Fatalf("result=%+v err=%v", result, err)
			}
		})
	}
}
