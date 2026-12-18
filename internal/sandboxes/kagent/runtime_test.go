package kagent

import (
	"context"
	"net"
	"testing"
	"time"

	guestpb "github.com/agent-substrate/env/proto/ateenv/v1alpha"
	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	provider "github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/sandboxes"
)

type controlServer struct {
	apiv1.UnimplementedSandboxServiceServer
	guestpb.UnimplementedProcessServiceServer
	deleteSandbox   func(context.Context, *apiv1.DeleteSandboxRequest) (*apiv1.DeleteSandboxResponse, error)
	create          *apiv1.CreateSandboxRequest
	startCalls      int
	createRemaining time.Duration
	output          []byte
}

func (s *controlServer) CreateSandbox(ctx context.Context, r *apiv1.CreateSandboxRequest) (*apiv1.CreateSandboxResponse, error) {
	s.create = r
	if deadline, ok := ctx.Deadline(); ok {
		s.createRemaining = time.Until(deadline)
	}
	return &apiv1.CreateSandboxResponse{Sandbox: &apiv1.Sandbox{Id: "sandbox-one", State: apiv1.RuntimeState_RUNTIME_STATE_READY, Operation: apiv1.RuntimeOperation_RUNTIME_OPERATION_NONE, ExpiresAt: timestamppb.New(time.Now().Add(time.Hour))}}, nil
}
func (s *controlServer) StartProcess(ctx context.Context, r *guestpb.StartProcessRequest) (*guestpb.Process, error) {
	s.startCalls++
	md, _ := metadata.FromIncomingContext(ctx)
	if md.Get("kagent-sandbox-id")[0] != "sandbox-one" || r.Cwd != "/data/workspace/repository" || r.Command[0] != "git" {
		return nil, status.Error(codes.InvalidArgument, "bad route")
	}
	return nil, status.Error(codes.Unavailable, "response lost")
}
func (s *controlServer) StreamProcessOutput(r *guestpb.StreamProcessOutputRequest, stream grpc.ServerStreamingServer[guestpb.ProcessOutput]) error {
	if r.Follow {
		return stream.Send(&guestpb.ProcessOutput{Output: &guestpb.ProcessOutput_Exit{Exit: &guestpb.Process{ExitCode: 0}}})
	}
	data := s.output
	if data == nil {
		data = []byte("hello")
	}
	return stream.Send(&guestpb.ProcessOutput{Output: &guestpb.ProcessOutput_Stdout{Stdout: data[r.StdoutOffset:]}})
}
func (s *controlServer) DeleteSandbox(ctx context.Context, r *apiv1.DeleteSandboxRequest) (*apiv1.DeleteSandboxResponse, error) {
	return s.deleteSandbox(ctx, r)
}

func controlClient(t *testing.T, s *controlServer) *Runtime {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	server := grpc.NewServer()
	apiv1.RegisterSandboxServiceServer(server, s)
	guestpb.RegisterProcessServiceServer(server, s)
	go func() { _ = server.Serve(l) }()
	c, err := provider.NewConnections("http://" + l.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, c.Close()); server.Stop() })
	return NewRuntime("team", c.Sandboxes())
}
func TestSandboxLifecycleAndUncertainProcessStart(t *testing.T) {
	s := &controlServer{}
	c := controlClient(t, s)
	box, err := c.Create(context.Background(), sandboxes.CreateRequest{RequestID: "stable", Template: "docs"})
	require.NoError(t, err)
	require.Equal(t, "sandbox-one", string(box.ID))
	require.Equal(t, "ready", box.State)
	require.Equal(t, "stable", s.create.RequestId)
	require.Equal(t, "docs", s.create.SandboxTemplate.Name)
	require.Equal(t, "team", s.create.SandboxTemplate.Namespace)
	require.NotNil(t, s.create.Ttl)
	require.Equal(t, int64(86400), s.create.Ttl.Seconds)
	require.Zero(t, s.create.Ttl.Nanos)
	_, err = c.StartProcess(context.Background(), string(box.ID), sandboxes.StartRequest{Command: []string{"git", "status"}, CWD: "/data/workspace/repository"})
	require.Error(t, err)
	require.Equal(t, 1, s.startCalls)
	process, err := c.ObserveProcess(context.Background(), string(box.ID), "process")
	require.NoError(t, err)
	require.Equal(t, int32(0), *process.ExitCode)
}

func TestRetryableLifecycle(t *testing.T) {
	require.True(t, new(Runtime).RetryableLifecycle(status.Error(codes.Unavailable, "lost")))
	require.False(t, new(Runtime).RetryableLifecycle(status.Error(codes.PermissionDenied, "denied")))
}

func TestSandboxLifecycleRetainsCallerDeadline(t *testing.T) {
	s := &controlServer{}
	c := controlClient(t, s)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	_, err := c.Create(ctx, sandboxes.CreateRequest{RequestID: "stable", Template: "docs"})
	require.NoError(t, err)
	require.Greater(t, s.createRemaining, 55*time.Second)
}

func TestSandboxDeletionRequiresConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		box      *apiv1.Sandbox
		err      error
		wantCode codes.Code
		retry    bool
	}{
		{name: "deleted", box: &apiv1.Sandbox{Id: "sandbox-one", State: apiv1.RuntimeState_RUNTIME_STATE_DELETED, Operation: apiv1.RuntimeOperation_RUNTIME_OPERATION_NONE}},
		{name: "absent", err: status.Error(codes.NotFound, "absent")},
		{name: "pending", box: &apiv1.Sandbox{Id: "sandbox-one", State: apiv1.RuntimeState_RUNTIME_STATE_DELETING, Operation: apiv1.RuntimeOperation_RUNTIME_OPERATION_DELETE}, wantCode: codes.Unavailable, retry: true},
		{name: "uncertain", wantCode: codes.Unavailable, retry: true},
		{name: "still active", box: &apiv1.Sandbox{Id: "sandbox-one", State: apiv1.RuntimeState_RUNTIME_STATE_READY}, wantCode: codes.Unavailable, retry: true},
		{name: "operation pending", box: &apiv1.Sandbox{Id: "sandbox-one", State: apiv1.RuntimeState_RUNTIME_STATE_DELETED, Operation: apiv1.RuntimeOperation_RUNTIME_OPERATION_DELETE}, wantCode: codes.Unavailable, retry: true},
		{name: "wrong identity", box: &apiv1.Sandbox{Id: "other", State: apiv1.RuntimeState_RUNTIME_STATE_DELETED}, wantCode: codes.Unknown},
		{name: "conflict", err: status.Error(codes.Aborted, "active operation"), wantCode: codes.Aborted, retry: true},
		{name: "outage", err: status.Error(codes.Unavailable, "lost"), wantCode: codes.Unavailable, retry: true},
		{name: "permanent", err: status.Error(codes.PermissionDenied, "denied"), wantCode: codes.PermissionDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &controlServer{deleteSandbox: func(ctx context.Context, r *apiv1.DeleteSandboxRequest) (*apiv1.DeleteSandboxResponse, error) {
				require.Equal(t, "sandbox-one", r.SandboxId)
				deadline, ok := ctx.Deadline()
				require.True(t, ok)
				require.Greater(t, time.Until(deadline), 55*time.Second)
				return &apiv1.DeleteSandboxResponse{Sandbox: tc.box}, tc.err
			}}
			c := controlClient(t, s)
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			err := c.Delete(ctx, "sandbox-one")
			require.Equal(t, tc.wantCode, status.Code(err))
			if err != nil {
				require.Equal(t, tc.retry, new(Runtime).RetryableLifecycle(err))
			}
		})
	}
}

func TestSandboxDeletionHonorsCancellation(t *testing.T) {
	started, stopped := make(chan struct{}), make(chan struct{})
	s := &controlServer{deleteSandbox: func(ctx context.Context, _ *apiv1.DeleteSandboxRequest) (*apiv1.DeleteSandboxResponse, error) {
		close(started)
		<-ctx.Done()
		close(stopped)
		return nil, ctx.Err()
	}}
	c := controlClient(t, s)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- c.Delete(ctx, "sandbox-one") }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("deletion did not reach provider")
	}
	cancel()
	require.Equal(t, codes.Canceled, status.Code(<-result))
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("provider did not receive cancellation")
	}
}
