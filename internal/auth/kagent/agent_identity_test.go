package kagent

import (
	"context"
	"crypto/x509"
	"net/http/httptest"
	"testing"
	"time"

	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/ember-workbench/briquettes/internal/auth"
	"github.com/ember-workbench/briquettes/internal/config"
)

type agentIdentityFixture struct {
	apiv1.UnimplementedAgentIdentityServiceServer
}

func (agentIdentityFixture) ResolveAgentIdentity(ctx context.Context, _ *apiv1.ResolveAgentIdentityRequest) (*apiv1.ResolveAgentIdentityResponse, error) {
	values := metadata.ValueFromIncomingContext(ctx, "authorization")
	if len(values) != 1 || values[0] != "Bearer verified-fixture" {
		return nil, status.Error(codes.PermissionDenied, "fixture caller was replaced")
	}
	return &apiv1.ResolveAgentIdentityResponse{SessionId: "active-context", RuntimeRevision: "pinned-revision",
		Agent: &apiv1.AgentIdentity{Namespace: "briquettes", Name: "foreman", Uid: "agent-uid"}}, nil
}

func TestAgentDirectoryUsesPinnedIdentityOverTLS(t *testing.T) {
	grpcServer := grpc.NewServer()
	apiv1.RegisterAgentIdentityServiceServer(grpcServer, agentIdentityFixture{})
	server := httptest.NewUnstartedServer(grpcServer)
	server.EnableHTTP2 = true
	server.StartTLS()
	t.Cleanup(server.Close)
	pool := x509.NewCertPool()
	pool.AddCert(server.Certificate())
	directory, err := NewAgentDirectory(server.URL, "briquettes", pool)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, directory.Close()) })
	ref, err := directory.AgentForActor(t.Context(), "active-context", "Bearer verified-fixture")
	require.NoError(t, err)
	require.Equal(t, config.AgentRef{Name: "foreman"}, ref)
	_, err = directory.AgentForActor(t.Context(), "other-context", "Bearer verified-fixture")
	require.ErrorIs(t, err, auth.ErrForbidden)
	_, err = directory.AgentForActor(t.Context(), "active-context", "Bearer replaced-fixture")
	require.ErrorIs(t, err, auth.ErrForbidden)

	other, err := NewAgentDirectory(server.URL, "other", pool)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, other.Close()) })
	_, err = other.AgentForActor(t.Context(), "active-context", "Bearer verified-fixture")
	require.ErrorIs(t, err, auth.ErrForbidden)

	timedOut, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	_, err = directory.AgentForActor(timedOut, "active-context", "Bearer verified-fixture")
	require.ErrorIs(t, err, auth.ErrUnavailable)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}
