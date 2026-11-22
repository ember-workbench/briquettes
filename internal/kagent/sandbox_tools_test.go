package kagent

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"

	guestpb "github.com/agent-substrate/env/proto/ateenv/v1alpha"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/ember-workbench/briquettes/internal/sandboxexec"
)

type toolControl struct {
	guestpb.UnimplementedProcessServiceServer
	guestpb.UnimplementedFileSystemServiceServer
	mu          sync.Mutex
	starts      int
	signals     int
	request     *guestpb.StartProcessRequest
	wait        bool
	streamCalls int
	stopped     chan struct{}
	fileWrites  int
}

func (s *toolControl) WriteFile(grpc.ClientStreamingServer[guestpb.WriteFileRequest, guestpb.WriteFileResponse]) error {
	s.mu.Lock()
	s.fileWrites++
	s.mu.Unlock()
	return status.Error(codes.PermissionDenied, "no helper or request-file transfer permitted")
}

func TestListFilesUsesProcessPrimitivesWithoutInjectedFiles(t *testing.T) {
	s := &toolControl{}
	c := toolClient(t, s)
	result, err := c.ExecuteTool(t.Context(), "box", "/repo", sandboxexec.ListFiles, []byte(`{}`))
	require.NoError(t, err)
	require.Equal(t, "hello 世界", result)
	s.mu.Lock()
	defer s.mu.Unlock()
	require.Equal(t, 1, s.starts)
	require.Zero(t, s.fileWrites)
}

func TestCommandForwardsNativeTimeoutAndLiteralArguments(t *testing.T) {
	s := &toolControl{}
	c := toolClient(t, s)
	_, err := c.ExecuteTool(t.Context(), "box", "/data/workspace/repository", sandboxexec.Bash, []byte(`{"command":"printf 'literal value'","timeout_seconds":600}`))
	require.NoError(t, err)
	s.mu.Lock()
	defer s.mu.Unlock()
	require.Equal(t, 600*time.Second, s.request.Timeout.AsDuration())
	require.Equal(t, "/data/workspace/repository", s.request.Cwd)
	require.Equal(t, []string{"bash", "-c", "printf 'literal value'"}, s.request.Command[len(s.request.Command)-3:])
	require.Zero(t, s.fileWrites)
}

func (s *toolControl) StartProcess(_ context.Context, r *guestpb.StartProcessRequest) (*guestpb.Process, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.starts++
	s.request = r
	return &guestpb.Process{ProcessId: "one", State: guestpb.ProcessState_PROCESS_STATE_RUNNING}, nil
}
func (s *toolControl) SignalProcess(_ context.Context, _ *guestpb.SignalProcessRequest) (*guestpb.Process, error) {
	s.mu.Lock()
	s.signals++
	if s.stopped != nil {
		close(s.stopped)
		s.stopped = nil
	}
	s.mu.Unlock()
	return &guestpb.Process{ProcessId: "one", State: guestpb.ProcessState_PROCESS_STATE_EXITED}, nil
}
func (s *toolControl) StreamProcessOutput(r *guestpb.StreamProcessOutputRequest, stream grpc.ServerStreamingServer[guestpb.ProcessOutput]) error {
	s.mu.Lock()
	s.streamCalls++
	stopped := s.stopped
	s.mu.Unlock()
	if !r.Follow {
		return status.Error(codes.InvalidArgument, "expected follow stream")
	}
	if s.wait {
		if stopped != nil {
			select {
			case <-stopped:
			case <-stream.Context().Done():
				return stream.Context().Err()
			}
		}
	}
	if err := stream.Send(&guestpb.ProcessOutput{Output: &guestpb.ProcessOutput_Stdout{Stdout: []byte("hello 世界")}}); err != nil {
		return err
	}
	return stream.Send(&guestpb.ProcessOutput{Output: &guestpb.ProcessOutput_Exit{Exit: &guestpb.Process{ExitCode: 0}}})
}
func toolClient(t *testing.T, s *toolControl) *Client {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	srv := grpc.NewServer()
	guestpb.RegisterProcessServiceServer(srv, s)
	guestpb.RegisterFileSystemServiceServer(srv, s)
	go func() { _ = srv.Serve(l) }()
	c, err := New("http://" + l.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close(); srv.Stop() })
	return c
}
func TestToolCancellationSignalsGuestWithoutRestart(t *testing.T) {
	s := &toolControl{wait: true}
	s.stopped = make(chan struct{})
	c := toolClient(t, s)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, err := c.ExecuteTool(ctx, "box", "/repo", sandboxexec.Bash, []byte(`{"command":"sleep 20"}`))
	require.Error(t, err)
	s.mu.Lock()
	defer s.mu.Unlock()
	require.Equal(t, 1, s.starts)
	require.Positive(t, s.signals)
	require.Equal(t, 2, s.streamCalls, "cancellation must observe command exit before returning")
}
