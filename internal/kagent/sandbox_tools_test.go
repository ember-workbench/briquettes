package kagent

import (
	"context"
	"io"
	"net"
	"strings"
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
	files       map[string][]byte
	writeModes  map[string]uint32
	wait        bool
	streamCalls int
	stopped     chan struct{}
}

func (s *toolControl) WriteFile(stream grpc.ClientStreamingServer[guestpb.WriteFileRequest, guestpb.WriteFileResponse]) error {
	var path string
	var mode uint32
	var data []byte
	for {
		r, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if r.Path != "" {
			path = r.Path
			mode = r.Mode
		}
		data = append(data, r.Chunk...)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.files == nil {
		s.files = map[string][]byte{}
		s.writeModes = map[string]uint32{}
	}
	s.files[path] = data
	s.writeModes[path] = mode
	return stream.SendAndClose(&guestpb.WriteFileResponse{BytesWritten: int64(len(data))})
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
	c, err := New("http://"+l.Addr().String(), WithSandboxTools([]byte("test-helper")))
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close(); srv.Stop() })
	return c
}
func TestToolExecutionWaitsAndReturnsReadableResult(t *testing.T) {
	s := &toolControl{}
	c := toolClient(t, s)
	require.NoError(t, c.PrepareTools(t.Context(), "box"))
	out, err := c.ExecuteTool(t.Context(), "box", "/repo", sandboxexec.Bash, []byte(`{"command":"printf hello","timeout_seconds":600}`))
	require.NoError(t, err)
	require.Equal(t, "hello 世界", out)
	s.mu.Lock()
	defer s.mu.Unlock()
	require.Equal(t, 1, s.starts)
	require.Equal(t, "/repo", s.request.Cwd)
	require.Greater(t, s.request.Timeout.AsDuration(), 600*time.Second)
	require.Equal(t, []byte("test-helper"), s.files[sandboxexec.GuestBinaryPath])
	require.Equal(t, uint32(0755), s.writeModes[sandboxexec.GuestBinaryPath])
	require.Len(t, s.files, 2)
	for path, data := range s.files {
		if strings.HasPrefix(path, sandboxexec.RequestPathPrefix) {
			require.Contains(t, string(data), `"command":"printf hello"`)
		}
	}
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
	require.Equal(t, 2, s.streamCalls, "cancellation must observe helper exit before returning")
}
