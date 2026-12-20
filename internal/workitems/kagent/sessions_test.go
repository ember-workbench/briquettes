package kagent

import (
	"context"
	"net"
	"testing"

	"github.com/google/uuid"
	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	"github.com/ember-workbench/briquettes/internal/agents"
	"github.com/ember-workbench/briquettes/internal/config"
	provider "github.com/ember-workbench/briquettes/internal/kagent"
)

type sessionServer struct {
	apiv1.UnimplementedSessionServiceServer
	session  *apiv1.CreateSessionRequest
	response *apiv1.Session
}

func (s *sessionServer) CreateSession(_ context.Context, r *apiv1.CreateSessionRequest) (*apiv1.CreateSessionResponse, error) {
	s.session = r
	return &apiv1.CreateSessionResponse{Session: s.response}, nil
}

func TestCreateSessionRoutesStableRequestToAssignedAgent(t *testing.T) {
	id := uuid.New()
	s := &sessionServer{response: &apiv1.Session{Id: "session-one", Agent: &apiv1.AgentProvenance{Uid: id.String()}, PreparedRevision: "pinned", AvailableRevision: "latest"}}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	server := grpc.NewServer()
	apiv1.RegisterSessionServiceServer(server, s)
	go func() { _ = server.Serve(l) }()
	defer server.Stop()
	connections, err := provider.NewConnections("http://" + l.Addr().String())
	require.NoError(t, err)
	defer connections.Close()
	c := NewSessions("team", connections.Sessions())
	session, err := c.CreateSession(context.Background(), config.AgentRef{Name: "spec"}, "stable-session")
	require.NoError(t, err)
	require.Equal(t, "session-one", session.SessionID)
	require.Equal(t, agents.ID(id), session.AgentID)
	require.Equal(t, "pinned", session.PreparedRevision)
	require.Equal(t, "stable-session", s.session.RequestId)
	require.Equal(t, "team", s.session.Agent.Namespace)
	require.Equal(t, "spec", s.session.Agent.Name)
}
