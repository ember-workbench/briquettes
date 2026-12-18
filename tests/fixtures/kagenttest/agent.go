// Package kagenttest serves local A2A fixtures for adapter tests.
package kagenttest

import (
	"context"
	"iter"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2agrpc/v1"
	"github.com/a2aproject/a2a-go/v2/a2asrv"
	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	"google.golang.org/grpc"
)

// Agent supplies controllable A2A responses and session provenance.
type Agent struct {
	SessionAgent *apiv1.ResourceReference
	ReadTask     func(*a2a.GetTaskRequest) (*a2a.Task, error)
	Stream       func(context.Context, *a2a.SendMessageRequest) iter.Seq2[a2a.Event, error]
	Observe      func(context.Context, *a2a.SubscribeToTaskRequest) iter.Seq2[a2a.Event, error]
	a2asrv.RequestHandler
	apiv1.UnimplementedSessionServiceServer
	List   func(*a2a.ListTasksRequest) (*a2a.ListTasksResponse, error)
	Send   func(context.Context, *a2a.SendMessageRequest) (a2a.SendMessageResult, error)
	Task   *a2a.Task
	Get    func(*a2a.GetTaskRequest)
	Cancel func(context.Context, *a2a.CancelTaskRequest) (*a2a.Task, error)
}

// SendMessage handles the corresponding test gateway request.
func (s *Agent) SendMessage(ctx context.Context, r *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
	return s.Send(ctx, r)
}

// GetTask handles the corresponding test gateway request.
func (s *Agent) GetTask(_ context.Context, r *a2a.GetTaskRequest) (*a2a.Task, error) {
	if s.ReadTask != nil {
		return s.ReadTask(r)
	}
	if s.Get != nil {
		s.Get(r)
	}
	return s.Task, nil
}

// GetExtendedAgentCard handles the corresponding test gateway request.
func (s *Agent) GetExtendedAgentCard(context.Context, *a2a.GetExtendedAgentCardRequest) (*a2a.AgentCard, error) {
	return &a2a.AgentCard{Name: "review", Version: "1", DefaultInputModes: []string{"text/plain"}, DefaultOutputModes: []string{"application/json"}, Description: "Summarizes supplied context.", SupportedInterfaces: []*a2a.AgentInterface{a2a.NewAgentInterface("http://agent", a2a.TransportProtocolGRPC)}, Capabilities: a2a.AgentCapabilities{PushNotifications: true}}, nil
}

// Serve exposes an agent over the local gateway protocol until test cleanup.
func Serve(t *testing.T, stub *Agent) string {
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

// CancelTask handles the corresponding test gateway request.
func (s *Agent) CancelTask(ctx context.Context, r *a2a.CancelTaskRequest) (*a2a.Task, error) {
	return s.Cancel(ctx, r)
}

// GetSession handles the corresponding test gateway request.
func (s *Agent) GetSession(_ context.Context, r *apiv1.GetSessionRequest) (*apiv1.GetSessionResponse, error) {
	ref := s.SessionAgent
	if ref == nil {
		ref = &apiv1.ResourceReference{Namespace: "briquettes", Name: "review"}
	}
	return &apiv1.GetSessionResponse{Session: &apiv1.Session{Id: r.SessionId, Agent: &apiv1.AgentProvenance{Ref: ref}}}, nil
}

// ListTasks handles the corresponding test gateway request.
func (s *Agent) ListTasks(_ context.Context, r *a2a.ListTasksRequest) (*a2a.ListTasksResponse, error) {
	if s.List != nil {
		return s.List(r)
	}
	tasks := []*a2a.Task{}
	if s.Task != nil {
		tasks = append(tasks, s.Task)
	}
	return &a2a.ListTasksResponse{Tasks: tasks}, nil
}

// SubscribeToTask handles the corresponding test gateway request.
func (s *Agent) SubscribeToTask(ctx context.Context, r *a2a.SubscribeToTaskRequest) iter.Seq2[a2a.Event, error] {
	if s.Observe != nil {
		return s.Observe(ctx, r)
	}
	return func(yield func(a2a.Event, error) bool) { yield(nil, a2a.ErrUnsupportedOperation) }
}

// SendStreamingMessage handles the corresponding test gateway request.
func (s *Agent) SendStreamingMessage(ctx context.Context, r *a2a.SendMessageRequest) iter.Seq2[a2a.Event, error] {
	return s.Stream(ctx, r)
}
