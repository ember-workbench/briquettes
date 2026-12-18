package kagent

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/url"
	"time"

	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/ember-workbench/briquettes/internal/auth"
	"github.com/ember-workbench/briquettes/internal/config"
)

const (
	// AgentIdentityAudience restricts forwarded actor credentials to kagent's metadata lookup.
	AgentIdentityAudience = "kagent-agent-info"
	identityLookupTimeout = 5 * time.Second
)

// AgentDirectory resolves the current kagent binding for a verified actor token.
type AgentDirectory struct {
	namespace string
	conn      *grpc.ClientConn
	client    apiv1.AgentIdentityServiceClient
}

// NewAgentDirectory connects to a fixed TLS-authenticated controller endpoint.
// Only agents in the Briquettes deployment namespace are admitted.
// The creator owns the connection and must close it.
func NewAgentDirectory(origin, namespace string, roots *x509.CertPool) (*AgentDirectory, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, fmt.Errorf("kagent identity origin must use HTTPS")
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	conn, err := grpc.NewClient("dns:///"+net.JoinHostPort(u.Hostname(), port), grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
		MinVersion: tls.VersionTLS12, RootCAs: roots, ServerName: u.Hostname(),
	})))
	if err != nil {
		return nil, err
	}
	return &AgentDirectory{namespace: namespace, conn: conn, client: apiv1.NewAgentIdentityServiceClient(conn)}, nil
}

// Close releases the identity RPC connection.
func (d *AgentDirectory) Close() error { return d.conn.Close() }

// AgentForActor asks kagent to validate its stored actor UID and agent binding.
// The credential belongs to the lookup RPC alone and is sent over verified TLS.
func (d *AgentDirectory) AgentForActor(ctx context.Context, sessionID, authorization string) (config.AgentRef, error) {
	ctx, cancel := context.WithTimeout(ctx, identityLookupTimeout)
	defer cancel()
	ctx = metadata.NewOutgoingContext(ctx, metadata.Pairs("authorization", authorization))
	resolved, err := d.client.ResolveAgentIdentity(ctx, &apiv1.ResolveAgentIdentityRequest{})
	if err != nil {
		switch status.Code(err) {
		case codes.NotFound, codes.PermissionDenied, codes.Unauthenticated:
			return config.AgentRef{}, auth.ErrForbidden
		default:
			if ctx.Err() != nil {
				return config.AgentRef{}, fmt.Errorf("%w: %w", auth.ErrUnavailable, ctx.Err())
			}
			return config.AgentRef{}, fmt.Errorf("%w: %w", auth.ErrUnavailable, err)
		}
	}
	actor := resolved.GetAgent()
	if resolved.GetSessionId() != sessionID || actor.GetUid() == "" || actor.GetNamespace() == "" || actor.GetNamespace() != d.namespace || actor.GetName() == "" {
		return config.AgentRef{}, auth.ErrForbidden
	}
	return config.AgentRef{Name: actor.GetName()}, nil
}
