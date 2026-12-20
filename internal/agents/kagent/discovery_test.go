package kagent

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/ember-workbench/briquettes/internal/agents"
	provider "github.com/ember-workbench/briquettes/internal/kagent"
)

type discoveryServer struct {
	apiv1.UnimplementedToolServiceServer
	malformed atomic.Bool
}

func (s *discoveryServer) ListToolServers(ctx context.Context, _ *apiv1.ListToolServersRequest) (*apiv1.ListToolServersResponse, error) {
	if s.malformed.Load() {
		return &apiv1.ListToolServersResponse{ToolServers: []*apiv1.ToolServer{{Ref: "team/extra/segment", GroupKind: "Service"}}}, nil
	}
	return &apiv1.ListToolServersResponse{ToolServers: []*apiv1.ToolServer{
		{Ref: "team/tools", GroupKind: "Service"},
		{Ref: "team/tools", GroupKind: "RemoteMCPServer.api.kagent.dev", DiscoveredTools: []*apiv1.DiscoveredTool{{Name: "read", Description: "Read files"}}},
		{Ref: "other/tools", GroupKind: "Service"},
	}}, nil
}

func TestMCPDiscovery(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	srv := grpc.NewServer()
	fixture := &discoveryServer{}
	apiv1.RegisterToolServiceServer(srv, fixture)
	go func() { _ = srv.Serve(l) }()
	defer srv.Stop()
	api, err := provider.NewControlAPI("http://" + l.Addr().String())
	require.NoError(t, err)
	defer api.Close()
	conn, err := api.Conn()
	require.NoError(t, err)
	rec := &recorder{}
	r := reconciler{namespace: "team", commands: rec, tools: apiv1.NewToolServiceClient(conn)}
	key := agents.Key{Kind: agents.DiscoveryKind, Name: "team"}
	result, err := r.Reconcile(t.Context(), key)
	require.NoError(t, err)
	require.Equal(t, time.Minute, result.RequeueAfter)
	require.Equal(t, []agents.MCPServer{
		{GroupKind: "Service", Name: "tools"},
		{GroupKind: "RemoteMCPServer.api.kagent.dev", Name: "tools", Tools: []agents.MCPTool{{Name: "read", Description: "Read files"}}},
	}, rec.servers)
	fixture.malformed.Store(true)
	_, err = r.Reconcile(t.Context(), key)
	require.Error(t, err)
	require.Equal(t, 1, rec.writes)
	srv.Stop()
	_, err = r.Reconcile(t.Context(), key)
	require.Equal(t, codes.Unavailable, status.Code(err))
	require.Equal(t, 1, rec.writes)
}
