package kagent

import (
	"context"
	"encoding/base64"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2agrpc/v1"
	"github.com/a2aproject/a2a-go/v2/errordetails"
	guestpb "github.com/agent-substrate/env/proto/ateenv/v1alpha"
	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/sandboxes"
)

type controlServer struct {
	apiv1.UnimplementedSandboxServiceServer
	apiv1.UnimplementedSessionServiceServer
	guestpb.UnimplementedProcessServiceServer
	create          *apiv1.CreateSandboxRequest
	session         *apiv1.CreateSessionRequest
	startCalls      int
	createRemaining time.Duration
	output          []byte
	notify          func(context.Context, *a2a.SendMessageRequest) (a2a.SendMessageResult, error)
}

func (s *controlServer) CreateSandbox(ctx context.Context, r *apiv1.CreateSandboxRequest) (*apiv1.CreateSandboxResponse, error) {
	s.create = r
	if deadline, ok := ctx.Deadline(); ok {
		s.createRemaining = time.Until(deadline)
	}
	return &apiv1.CreateSandboxResponse{Sandbox: &apiv1.Sandbox{Id: "sandbox-one", State: apiv1.RuntimeState_RUNTIME_STATE_READY, Operation: apiv1.RuntimeOperation_RUNTIME_OPERATION_NONE, ExpiresAt: timestamppb.New(time.Now().Add(time.Hour))}}, nil
}
func (s *controlServer) CreateSession(_ context.Context, r *apiv1.CreateSessionRequest) (*apiv1.CreateSessionResponse, error) {
	s.session = r
	return &apiv1.CreateSessionResponse{Session: &apiv1.Session{Id: "session-one"}}, nil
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
func controlClient(t *testing.T, s *controlServer) *Client {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	server := grpc.NewServer()
	apiv1.RegisterSandboxServiceServer(server, s)
	a2agrpc.NewHandler(&wireAgent{send: func(ctx context.Context, r *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
		return s.notify(ctx, r)
	}}).RegisterWith(server)
	apiv1.RegisterSessionServiceServer(server, s)
	guestpb.RegisterProcessServiceServer(server, s)
	go func() { _ = server.Serve(l) }()
	c, err := New("http://" + l.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, c.Close()); server.Stop() })
	return c
}
func TestSandboxLifecycleAndUncertainProcessStart(t *testing.T) {
	s := &controlServer{}
	c := controlClient(t, s)
	box, err := c.Create(context.Background(), sandboxes.CreateRequest{RequestID: "stable", Namespace: "team", Template: "docs"})
	require.NoError(t, err)
	require.Equal(t, "sandbox-one", box.ID)
	require.Equal(t, "ready", box.State)
	require.Equal(t, "stable", s.create.RequestId)
	require.Equal(t, "docs", s.create.SandboxTemplate.Name)
	_, err = c.StartProcess(context.Background(), box.ID, sandboxes.StartRequest{Command: []string{"git", "status"}, CWD: "/data/workspace/repository"})
	require.Error(t, err)
	require.Equal(t, 1, s.startCalls)
	out, err := c.ReadOutputs(context.Background(), box.ID, sandboxes.OutputRequest{ProcessID: "process"})
	require.NoError(t, err)
	require.Equal(t, "aGVsbG8=", out.StdoutBase64)
	require.Equal(t, int64(5), out.StdoutOffset)
	process, err := c.ObserveProcess(context.Background(), box.ID, "process")
	require.NoError(t, err)
	require.Equal(t, int32(0), *process.ExitCode)
	session, err := c.CreateExpertSession(context.Background(), config.AgentRef{Namespace: "team", Name: "spec"}, "stable-session")
	require.NoError(t, err)
	require.Equal(t, "session-one", session)
	require.Equal(t, "stable-session", s.session.RequestId)
}

func (s *controlServer) GetSession(_ context.Context, r *apiv1.GetSessionRequest) (*apiv1.GetSessionResponse, error) {
	return &apiv1.GetSessionResponse{Session: &apiv1.Session{Id: r.SessionId, Agent: &apiv1.AgentProvenance{Ref: &apiv1.ResourceReference{Namespace: "team", Name: "foreman"}}}}, nil
}
func TestNoticeContinuesExistingConversation(t *testing.T) {
	calls := 0
	s := &controlServer{notify: func(_ context.Context, r *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
		calls++
		require.Equal(t, "team/foreman", r.Tenant)
		require.Equal(t, "owner", r.Message.ContextID)
		require.True(t, r.Config.ReturnImmediately)
		require.Nil(t, r.Config.PushConfig)
		return &a2a.Task{ID: "notice", ContextID: r.Message.ContextID}, nil
	}}
	c := controlClient(t, s)
	ref, err := c.NotifyConversation(t.Context(), ConversationNotice{SessionID: "owner", MessageID: "event", Message: "Sandbox ready."})
	require.NoError(t, err)
	require.Equal(t, "notice", ref.TaskID)
	require.Equal(t, 1, calls)
	s.notify = func(context.Context, *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
		return &a2a.Task{ID: "notice", ContextID: "wrong"}, nil
	}
	_, err = c.NotifyConversation(t.Context(), ConversationNotice{SessionID: "owner", Message: "Ready"})
	require.Error(t, err)
}
func TestActiveConversationRejectionIsRetryableForResponseNotices(t *testing.T) {
	controller := &controlServer{notify: func(context.Context, *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
		return nil, a2a.NewError(a2a.ErrUnsupportedOperation, "resource conflict")
	}}
	client := controlClient(t, controller)
	_, err := client.NotifyConversation(t.Context(), ConversationNotice{SessionID: "owner", MessageID: "notice-1", Message: "Response ready"})
	require.Error(t, err)
	require.True(t, NoticeRetryable(err))
	require.False(t, NotAccepted(err))
	require.False(t, NoticeRetryable(a2a.NewError(a2a.ErrUnsupportedOperation, "not supported")))

	controller.notify = func(context.Context, *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
		return nil, status.Error(codes.Unavailable, "lost send response")
	}
	_, err = client.NotifyConversation(t.Context(), ConversationNotice{SessionID: "owner", MessageID: "notice-1", Message: "Response ready"})
	require.Error(t, err)
	require.True(t, NoticeRetryable(err), "transport failures are replayable for the same opening message")
}

func TestRetryClassificationRequiresUpstreamProof(t *testing.T) {
	require.True(t, NotAccepted(a2a.NewError(a2a.ErrUnsupportedOperation, "busy").WithErrorInfoMeta(map[string]string{"reason": "KAGENT_SEND_NOT_ACCEPTED"})))
	for _, err := range []error{status.Error(codes.Unavailable, "lost"), a2a.NewError(a2a.ErrInternalError, "lost").WithErrorInfoMeta(map[string]string{"reason": "KAGENT_SEND_NOT_ACCEPTED"}), a2a.NewError(a2a.ErrUnsupportedOperation, "busy").WithTypedDetails(errordetails.NewErrorInfo("UNSUPPORTED_OPERATION", "wrong", map[string]string{"reason": "KAGENT_SEND_NOT_ACCEPTED"}))} {
		require.False(t, NotAccepted(err))
	}
	require.True(t, RetryableLifecycle(status.Error(codes.Unavailable, "lost")))
	require.False(t, RetryableLifecycle(status.Error(codes.PermissionDenied, "denied")))
}

func TestSandboxWireBudgetsAllowLifecycleAndOutputPaging(t *testing.T) {
	s := &controlServer{output: []byte(strings.Repeat("x", 1048699))}
	c := controlClient(t, s)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	_, err := c.Create(ctx, sandboxes.CreateRequest{RequestID: "stable", Namespace: "team", Template: "docs"})
	require.NoError(t, err)
	require.Greater(t, s.createRemaining, 55*time.Second, "inline creation must retain the caller's lifecycle allowance")
	first, err := c.ReadOutputs(t.Context(), "sandbox-one", sandboxes.OutputRequest{ProcessID: "p"})
	require.NoError(t, err)
	require.True(t, first.Truncated)
	require.Equal(t, int64(1048576), first.StdoutOffset)
	second, err := c.ReadOutputs(t.Context(), "sandbox-one", sandboxes.OutputRequest{ProcessID: "p", StdoutOffset: first.StdoutOffset})
	require.NoError(t, err)
	require.False(t, second.Truncated)
	require.Equal(t, int64(1048699), second.StdoutOffset)
	require.Equal(t, base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", 123))), second.StdoutBase64)
}
