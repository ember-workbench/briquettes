package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	guestpb "github.com/agent-substrate/env/proto/ateenv/v1alpha"
	"github.com/google/uuid"
	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/coordination"
	"github.com/ember-workbench/briquettes/internal/experts"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/mcpserver"
	"github.com/ember-workbench/briquettes/internal/sandboxes"
	"github.com/ember-workbench/briquettes/internal/sandboxexec"
	"github.com/ember-workbench/briquettes/internal/server"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

type sandboxJob struct {
	done   chan struct{}
	cancel context.CancelFunc
	output string
}
type sandboxGuest struct {
	apiv1.UnimplementedSandboxServiceServer
	guestpb.UnimplementedProcessServiceServer
	guestpb.UnimplementedFileSystemServiceServer
	mu       sync.Mutex
	root     string
	boxes    map[string]*apiv1.Sandbox
	roots    map[string]string
	files    map[string]map[string][]byte
	creates  []*apiv1.CreateSandboxRequest
	commands map[string][]*guestpb.StartProcessRequest
	jobs     map[string]*sandboxJob
}

func (g *sandboxGuest) register(s *grpc.Server) {
	apiv1.RegisterSandboxServiceServer(s, g)
	guestpb.RegisterProcessServiceServer(s, g)
	guestpb.RegisterFileSystemServiceServer(s, g)
}
func (g *sandboxGuest) CreateSandbox(_ context.Context, r *apiv1.CreateSandboxRequest) (*apiv1.CreateSandboxResponse, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.boxes == nil {
		g.boxes = map[string]*apiv1.Sandbox{}
		g.roots = map[string]string{}
		g.files = map[string]map[string][]byte{}
		g.commands = map[string][]*guestpb.StartProcessRequest{}
		g.jobs = map[string]*sandboxJob{}
	}
	id := uuid.NewSHA1(uuid.NameSpaceURL, []byte(r.RequestId)).String()
	if g.boxes[id] == nil {
		g.creates = append(g.creates, r)
		g.boxes[id] = &apiv1.Sandbox{Id: id, State: apiv1.RuntimeState_RUNTIME_STATE_READY, Operation: apiv1.RuntimeOperation_RUNTIME_OPERATION_NONE, ExpiresAt: timestamppb.New(time.Now().Add(time.Hour))}
		g.roots[id] = filepath.Join(g.root, id)
		if err := os.MkdirAll(g.roots[id], 0755); err != nil {
			return nil, err
		}
		g.files[id] = map[string][]byte{}
	}
	return &apiv1.CreateSandboxResponse{Sandbox: g.boxes[id]}, nil
}
func (g *sandboxGuest) GetSandbox(_ context.Context, r *apiv1.GetSandboxRequest) (*apiv1.GetSandboxResponse, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return &apiv1.GetSandboxResponse{Sandbox: g.boxes[r.SandboxId]}, nil
}
func guestID(ctx context.Context) string {
	md, _ := metadata.FromIncomingContext(ctx)
	return md.Get("kagent-sandbox-id")[0]
}
func (g *sandboxGuest) StartProcess(ctx context.Context, r *guestpb.StartProcessRequest) (*guestpb.Process, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	id := guestID(ctx)
	g.commands[id] = append(g.commands[id], r)
	if r.Command[0] != "/data/workspace/.briquettes/mr-sandbox-tools" {
		return &guestpb.Process{ProcessId: "clone", State: guestpb.ProcessState_PROCESS_STATE_RUNNING}, nil
	}
	var request sandboxexec.Request
	if err := json.Unmarshal(g.files[id][r.Command[1]], &request); err != nil {
		return nil, err
	}
	delete(g.files[id], r.Command[1])
	p := uuid.NewString()
	jobctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), r.Timeout.AsDuration())
	job := &sandboxJob{done: make(chan struct{}), cancel: cancel}
	g.jobs[p] = job
	root := g.roots[id]
	go func() {
		defer cancel()
		job.output = sandboxexec.Execute(jobctx, root, request.Operation, request.Input)
		close(job.done)
	}()
	return &guestpb.Process{ProcessId: p, State: guestpb.ProcessState_PROCESS_STATE_RUNNING}, nil
}
func (g *sandboxGuest) SignalProcess(_ context.Context, r *guestpb.SignalProcessRequest) (*guestpb.Process, error) {
	g.mu.Lock()
	job := g.jobs[r.ProcessId]
	g.mu.Unlock()
	if job != nil {
		job.cancel()
	}
	return &guestpb.Process{ProcessId: r.ProcessId, State: guestpb.ProcessState_PROCESS_STATE_EXITED}, nil
}
func (g *sandboxGuest) StreamProcessOutput(r *guestpb.StreamProcessOutputRequest, s grpc.ServerStreamingServer[guestpb.ProcessOutput]) error {
	g.mu.Lock()
	job := g.jobs[r.ProcessId]
	g.mu.Unlock()
	if job != nil {
		select {
		case <-job.done:
		case <-s.Context().Done():
			return s.Context().Err()
		}
		if err := s.Send(&guestpb.ProcessOutput{Output: &guestpb.ProcessOutput_Stdout{Stdout: []byte(job.output)}}); err != nil {
			return err
		}
	}
	return s.Send(&guestpb.ProcessOutput{Output: &guestpb.ProcessOutput_Exit{Exit: &guestpb.Process{ProcessId: r.ProcessId, State: guestpb.ProcessState_PROCESS_STATE_EXITED, ExitCode: 0}}})
}
func (g *sandboxGuest) WriteFile(s grpc.ClientStreamingServer[guestpb.WriteFileRequest, guestpb.WriteFileResponse]) error {
	var path string
	var data []byte
	for {
		r, err := s.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if r.Path != "" {
			path = r.Path
		}
		data = append(data, r.Chunk...)
	}
	g.mu.Lock()
	g.files[guestID(s.Context())][path] = data
	g.mu.Unlock()
	return s.SendAndClose(&guestpb.WriteFileResponse{BytesWritten: int64(len(data))})
}
func callTextTool(ctx context.Context, c *mcp.ClientSession, name string, args any) (string, error) {
	r, err := c.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return "", err
	}
	if r.IsError {
		return "", fmt.Errorf("tool error: %v", r.Content)
	}
	if r.StructuredContent != nil || len(r.Content) != 1 {
		return "", fmt.Errorf("expected one readable content block")
	}
	text, ok := r.Content[0].(*mcp.TextContent)
	if !ok {
		return "", fmt.Errorf("expected text")
	}
	return text.Text, nil
}
func TestSharedSandboxLocalToolsAndFirstDispatch(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	agent := &toolAgent{}
	guest := &sandboxGuest{root: t.TempDir()}
	remote, err := kagent.New(agentGateway(t, agent, guest.register), kagent.WithSandboxTools([]byte("fixture executable")))
	require.NoError(t, err)
	defer remote.Close()
	memory := newMemoryTemporal(t)
	memory.remote = remote
	cfg := testConfig()
	cfg.Repositories["demo"] = config.RepositoryConfig{URL: "https://gateway.example/git/org/demo.git", Sandbox: &config.SandboxTemplateRef{Namespace: "briquettes", Template: "markdown"}}
	service := &coordination.Service{Client: memory.client, Config: cfg, Remote: remote}
	boxes := &sandboxes.Service{Runtime: remote, Resolver: service}
	handler, err := server.New(service, mcpserver.New(service, boxes))
	require.NoError(t, err)
	app := httptest.NewServer(handler)
	defer app.Close()
	foreman, err := connectMCP(ctx, app.URL+"/mcp", foremanSession)
	require.NoError(t, err)
	defer foreman.Close()
	var created struct {
		ID string `json:"work_item_id"`
	}
	require.NoError(t, callTool(ctx, foreman, "br_create_work_item", map[string]any{"title": "Document", "description": "Write a proposal", "repository": "demo"}, &created))
	ready := make(chan struct{}, 2)
	agent.onSend = func(_ context.Context, r *a2a.SendMessageRequest) error {
		if r.Tenant == "briquettes/foreman" {
			ready <- struct{}{}
			return nil
		}
		if r.Tenant != "briquettes/spec" {
			return nil
		}
		expert, err := connectMCP(ctx, app.URL+"/mcp", r.Message.ContextID)
		if err != nil {
			return err
		}
		defer expert.Close()
		_, err = callTextTool(ctx, expert, "br_sandbox_write_file", map[string]any{"file_path": "SPEC.md", "content": "# Proposal\n"})
		return err
	}
	var requested sandboxes.RequestResponse
	require.NoError(t, callTool(ctx, foreman, "br_request_sandbox", map[string]any{}, &requested))
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal("no readiness notice")
	}
	var sent experts.MessageResponse
	require.NoError(t, callTool(ctx, foreman, "br_send_spec_message", map[string]any{"message": "Write a proposal"}, &sent))
	require.NoError(t, callTool(ctx, foreman, "br_send_review_message", map[string]any{"message": "Review it"}, &sent))
	agent.waitForAcceptance(t, sent.RequestID)
	var item workitems.WorkItem
	require.NoError(t, callTool(ctx, foreman, "br_get_work_item", map[string]any{}, &item))
	reviewer, err := connectMCP(ctx, app.URL+"/mcp", item.Experts["review"].SessionID)
	require.NoError(t, err)
	defer reviewer.Close()
	text, err := callTextTool(ctx, reviewer, "br_sandbox_read_file", map[string]any{"file_path": "SPEC.md"})
	require.NoError(t, err)
	require.Equal(t, "     1|# Proposal", text)
	text, err = callTextTool(ctx, foreman, "br_sandbox_list_files", map[string]any{})
	require.NoError(t, err)
	require.Contains(t, text, "SPEC.md\t11")
	text, err = callTextTool(ctx, reviewer, "br_sandbox_edit_file", map[string]any{"file_path": "SPEC.md", "old_string": "Proposal", "new_string": "Reviewed"})
	require.NoError(t, err)
	require.Contains(t, text, "Successfully edited")
	text, err = callTextTool(ctx, reviewer, "br_sandbox_grep_file", map[string]any{"path": ".", "pattern": "reviewed", "recursive": true, "ignore_case": true})
	require.NoError(t, err)
	require.Contains(t, text, "SPEC.md:1:# Reviewed")
	text, err = callTextTool(ctx, reviewer, "br_sandbox_bash", map[string]any{"command": "printf 'hello'; printf ' stderr' >&2"})
	require.NoError(t, err)
	require.Equal(t, "hello stderr", text)
	_, err = callTextTool(ctx, reviewer, "br_sandbox_write_file", map[string]any{"file_path": "large.md", "content": strings.Repeat("x", 1<<20)})
	require.NoError(t, err)
	guest.mu.Lock()
	require.Len(t, guest.creates, 1)
	for id, commands := range guest.commands {
		require.Equal(t, []string{"git", "clone", "--branch", "main", "--", "https://gateway.example/git/org/demo.git", "/data/workspace/repository"}, commands[0].Command)
		require.Equal(t, []byte("fixture executable"), guest.files[id][sandboxexec.GuestBinaryPath])
	}
	guest.mu.Unlock()
	for _, name := range []string{"br_read_sandbox_file", "br_start_sandbox_process", "br_read_sandbox_outputs", "br_get_sandbox_process"} {
		_, err := callTextTool(ctx, reviewer, name, map[string]any{})
		require.Error(t, err)
	}
	other, err := connectMCP(ctx, app.URL+"/mcp", "41924c9a-005f-46dc-a3a0-5b556bba721d")
	require.NoError(t, err)
	defer other.Close()
	_, err = callTextTool(ctx, other, "br_sandbox_read_file", map[string]any{"file_path": "SPEC.md"})
	require.Error(t, err)
	require.NoError(t, callTool(ctx, other, "br_create_work_item", map[string]any{"title": "Other", "description": "Separate sandbox", "repository": "demo"}, &created))
	require.NoError(t, callTool(ctx, other, "br_request_sandbox", map[string]any{}, &requested))
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal("no second notice")
	}
	text, err = callTextTool(ctx, other, "br_sandbox_read_file", map[string]any{"file_path": "SPEC.md"})
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(text, "Error:"))
	require.Contains(t, text, "no such file")
	require.NoError(t, callTool(ctx, foreman, "br_complete_work_item", map[string]any{"summary": "Reviewed"}, &item))
	_, err = callTextTool(ctx, reviewer, "br_sandbox_read_file", map[string]any{"file_path": "SPEC.md"})
	require.Error(t, err)
}
