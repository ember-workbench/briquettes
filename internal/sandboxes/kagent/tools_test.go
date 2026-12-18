package kagent

import (
	"bytes"
	"context"
	"encoding/json"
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

	provider "github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/sandboxes/sandboxexec"
)

type toolControl struct {
	guestpb.UnimplementedProcessServiceServer
	guestpb.UnimplementedFileSystemServiceServer
	mu           sync.Mutex
	starts       int
	signals      int
	request      *guestpb.StartProcessRequest
	wait         bool
	streamCalls  int
	stopped      chan struct{}
	fileWrites   int
	missing      bool
	output       []byte
	deadlineLead time.Duration
	streamErr    error
}

func (s *toolControl) WriteFile(stream grpc.ClientStreamingServer[guestpb.WriteFileRequest, guestpb.WriteFileResponse]) error {
	s.mu.Lock()
	s.fileWrites++
	s.mu.Unlock()
	return status.Error(codes.PermissionDenied, "shell commands must not write discovery files")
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

func TestCommandInheritsGuestTimeoutAndPreservesLiteralArguments(t *testing.T) {
	s := &toolControl{}
	c := toolClient(t, s)
	_, err := c.ExecuteTool(t.Context(), "box", "/data/workspace/repository", sandboxexec.Bash, []byte(`{"command":"printf 'literal value'"}`))
	require.NoError(t, err)
	s.mu.Lock()
	defer s.mu.Unlock()
	require.Nil(t, s.request.Timeout)
	require.Equal(t, "/data/workspace/repository", s.request.Cwd)
	require.Equal(t, []string{"bash", "-c", "printf 'literal value'"}, s.request.Command[len(s.request.Command)-3:])
	require.Zero(t, s.fileWrites)
}

func (s *toolControl) GetProcess(_ context.Context, r *guestpb.GetProcessRequest) (*guestpb.Process, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.missing {
		return nil, status.Error(codes.NotFound, "process no longer retained")
	}
	state := guestpb.ProcessState_PROCESS_STATE_RUNNING
	if !s.wait || s.signals > 0 {
		state = guestpb.ProcessState_PROCESS_STATE_EXITED
	}
	return &guestpb.Process{ProcessId: r.ProcessId, State: state}, nil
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
	if s.streamErr != nil {
		return s.streamErr
	}
	if s.wait {
		if !r.Follow {
			return nil
		}
		if s.deadlineLead > 0 {
			deadline, ok := stream.Context().Deadline()
			if !ok {
				return status.Error(codes.Internal, "missing RPC deadline")
			}
			timer := time.NewTimer(max(0, time.Until(deadline)-s.deadlineLead))
			defer timer.Stop()
			select {
			case <-timer.C:
				return status.Error(codes.DeadlineExceeded, "remote deadline arrived before local context")
			case <-stream.Context().Done():
				return stream.Context().Err()
			}
		}
		if stopped != nil {
			select {
			case <-stopped:
			case <-stream.Context().Done():
				return stream.Context().Err()
			}
		}
	}
	payload := s.output
	if payload == nil {
		payload = []byte("hello 世界")
	}
	if r.StdoutOffset < int64(len(payload)) {
		if err := stream.Send(&guestpb.ProcessOutput{Output: &guestpb.ProcessOutput_Stdout{Stdout: payload[r.StdoutOffset:]}}); err != nil {
			return err
		}
	}
	return stream.Send(&guestpb.ProcessOutput{Output: &guestpb.ProcessOutput_Exit{Exit: &guestpb.Process{ExitCode: 0}}})
}

func TestCommandOutputPagination(t *testing.T) {
	for _, tc := range []struct {
		name        string
		output      []byte
		firstOffset int64
		wantText    string
	}{
		{name: "invalid continuation bytes", output: bytes.Repeat([]byte{0x80}, 70000), firstOffset: 65536},
		{name: "valid rune across page boundary", output: []byte(strings.Repeat("界", 24000)), firstOffset: 65535, wantText: strings.Repeat("界", 24000)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &toolControl{output: tc.output}
			c := toolClient(t, s)
			out, err := c.ExecuteTool(t.Context(), "box", "/repo", sandboxexec.Bash, []byte(`{"command":"emit output"}`))
			require.NoError(t, err)
			var result sandboxexec.CommandResult
			require.NoError(t, json.Unmarshal([]byte(out), &result))
			require.True(t, result.MoreOutput)
			require.Equal(t, tc.firstOffset, result.StdoutOffset)
			first := result.Output
			request, err := json.Marshal(sandboxexec.ReadCommandRequest{Handle: result.Handle, StdoutOffset: result.StdoutOffset})
			require.NoError(t, err)
			out, err = c.ExecuteTool(t.Context(), "box", "/repo", sandboxexec.ReadCommand, request)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal([]byte(out), &result))
			require.EqualValues(t, len(tc.output), result.StdoutOffset)
			require.False(t, result.MoreOutput)
			require.Equal(t, "exited", result.Status)
			require.NotNil(t, result.ExitCode)
			require.Zero(t, *result.ExitCode)
			if tc.wantText != "" {
				require.Equal(t, tc.wantText, first+result.Output)
			}
		})
	}
}

func toolClient(t *testing.T, s *toolControl) *Tools {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	srv := grpc.NewServer()
	guestpb.RegisterProcessServiceServer(srv, s)
	guestpb.RegisterFileSystemServiceServer(srv, s)
	go func() { _ = srv.Serve(l) }()
	c, err := provider.NewConnections("http://" + l.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close(); srv.Stop() })
	return NewTools(c.Sandboxes())
}
func TestObservationCancellationPreservesGuestCommand(t *testing.T) {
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
	require.Zero(t, s.signals)
	require.Equal(t, 1, s.streamCalls)
}

func TestCommandHandleCanBeReadAndCancelledByAnotherClient(t *testing.T) {
	s := &toolControl{wait: true, stopped: make(chan struct{})}
	c := toolClient(t, s)
	out, err := c.ExecuteTool(t.Context(), "box", "/repo", sandboxexec.Bash, []byte(`{"command":"sleep 20","wait_seconds":0}`))
	require.NoError(t, err)
	var result sandboxexec.CommandResult
	require.NoError(t, json.Unmarshal([]byte(out), &result))
	require.Equal(t, "running", result.Status)
	// Rebuild the adapter: no command registry lives in this client.
	replacement := NewTools(c.api)
	read, err := json.Marshal(sandboxexec.ReadCommandRequest{Handle: result.Handle, WaitSeconds: new(int)})
	require.NoError(t, err)
	_, err = replacement.ExecuteTool(t.Context(), "other-box", "/repo", sandboxexec.ReadCommand, read)
	require.ErrorContains(t, err, "does not belong")
	cancel, err := json.Marshal(sandboxexec.CommandRequest{Handle: result.Handle})
	require.NoError(t, err)
	out, err = replacement.ExecuteTool(t.Context(), "box", "/repo", sandboxexec.CancelCommand, cancel)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(out), &result))
	require.Equal(t, "exited", result.Status)
	s.mu.Lock()
	defer s.mu.Unlock()
	require.Equal(t, 1, s.starts)
	require.Equal(t, 1, s.signals)
}

func TestCommandWaitDeadlineReturnsHandleWithoutKillingProcess(t *testing.T) {
	s := &toolControl{wait: true, stopped: make(chan struct{})}
	c := toolClient(t, s)
	started := time.Now()
	out, err := c.ExecuteTool(t.Context(), "box", "/repo", sandboxexec.Bash, []byte(`{"command":"sleep 20","wait_seconds":1}`))
	require.NoError(t, err)
	require.Less(t, time.Since(started), 3*time.Second)
	var result sandboxexec.CommandResult
	require.NoError(t, json.Unmarshal([]byte(out), &result))
	require.Equal(t, "running", result.Status)
	require.NotEmpty(t, result.Handle)
	s.mu.Lock()
	require.Equal(t, 1, s.starts)
	require.Zero(t, s.signals)
	s.mu.Unlock()
	request, err := json.Marshal(sandboxexec.CommandRequest{Handle: result.Handle})
	require.NoError(t, err)
	_, err = c.ExecuteTool(t.Context(), "box", "/repo", sandboxexec.CancelCommand, request)
	require.NoError(t, err)
}

func TestCommandWaitDoesNotDependOnRPCDeadlineOrdering(t *testing.T) {
	s := &toolControl{wait: true, deadlineLead: 50 * time.Millisecond}
	c := toolClient(t, s)
	out, err := c.ExecuteTool(t.Context(), "box", "/repo", sandboxexec.Bash, []byte(`{"command":"sleep 20","wait_seconds":1}`))
	require.NoError(t, err)
	var result sandboxexec.CommandResult
	require.NoError(t, json.Unmarshal([]byte(out), &result))
	require.Equal(t, "running", result.Status)
	require.NotEmpty(t, result.Handle)
	s.mu.Lock()
	defer s.mu.Unlock()
	require.Equal(t, 1, s.starts)
	require.Zero(t, s.signals)
}

func TestCommandObservationPreservesUpstreamErrors(t *testing.T) {
	for _, code := range []codes.Code{codes.DeadlineExceeded, codes.Unavailable} {
		t.Run(code.String(), func(t *testing.T) {
			s := &toolControl{wait: true, streamErr: status.Error(code, "upstream failed before observation window elapsed")}
			c := toolClient(t, s)
			request, err := json.Marshal(sandboxexec.ReadCommandRequest{Handle: commandHandle("box", "one")})
			require.NoError(t, err)
			_, err = c.ExecuteTool(t.Context(), "box", "/repo", sandboxexec.ReadCommand, request)
			require.Error(t, err)
			require.Equal(t, code, status.Code(err))
			if code == codes.DeadlineExceeded {
				require.ErrorIs(t, err, context.DeadlineExceeded)
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			require.Zero(t, s.starts)
			require.Zero(t, s.signals)
		})
	}
}

func TestMissingCommandIsUnknownAndNeverRestarted(t *testing.T) {
	s := &toolControl{missing: true}
	c := toolClient(t, s)
	request, err := json.Marshal(sandboxexec.CommandRequest{Handle: commandHandle("box", "lost")})
	require.NoError(t, err)
	for _, operation := range []string{sandboxexec.ReadCommand, sandboxexec.CancelCommand} {
		out, err := c.ExecuteTool(t.Context(), "box", "/repo", operation, request)
		require.NoError(t, err)
		var result sandboxexec.CommandResult
		require.NoError(t, json.Unmarshal([]byte(out), &result))
		require.Equal(t, "unknown", result.Status)
		require.Nil(t, result.ExitCode)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	require.Zero(t, s.starts)
	require.Zero(t, s.signals)
}
