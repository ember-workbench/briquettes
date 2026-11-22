package integration

import (
	"context"
	"encoding/base64"
	"io"
	"net/http/httptest"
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
	"github.com/ember-workbench/briquettes/internal/server"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

type sandboxGuest struct {
	apiv1.UnimplementedSandboxServiceServer
	guestpb.UnimplementedProcessServiceServer
	guestpb.UnimplementedFileSystemServiceServer
	mu           sync.Mutex
	boxes        map[string]*apiv1.Sandbox
	files        map[string]map[string][]byte
	creates      []*apiv1.CreateSandboxRequest
	commands     map[string][]*guestpb.StartProcessRequest
	processReads []string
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
		g.files = map[string]map[string][]byte{}
		g.commands = map[string][]*guestpb.StartProcessRequest{}
	}
	id := uuid.NewSHA1(uuid.NameSpaceURL, []byte(r.RequestId)).String()
	if g.boxes[id] == nil {
		g.creates = append(g.creates, r)
		g.boxes[id] = &apiv1.Sandbox{Id: id, State: apiv1.RuntimeState_RUNTIME_STATE_READY, Operation: apiv1.RuntimeOperation_RUNTIME_OPERATION_NONE, ExpiresAt: timestamppb.New(time.Now().Add(time.Hour))}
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
	return &guestpb.Process{ProcessId: "same-process", State: guestpb.ProcessState_PROCESS_STATE_RUNNING}, nil
}
func (g *sandboxGuest) GetProcess(ctx context.Context, _ *guestpb.GetProcessRequest) (*guestpb.Process, error) {
	g.mu.Lock()
	g.processReads = append(g.processReads, guestID(ctx))
	g.mu.Unlock()
	return &guestpb.Process{ProcessId: "same-process", State: guestpb.ProcessState_PROCESS_STATE_EXITED, ExitCode: 0}, nil
}
func (g *sandboxGuest) StreamProcessOutput(_ *guestpb.StreamProcessOutputRequest, s grpc.ServerStreamingServer[guestpb.ProcessOutput]) error {
	return s.Send(&guestpb.ProcessOutput{Output: &guestpb.ProcessOutput_Exit{Exit: &guestpb.Process{ProcessId: "same-process", State: guestpb.ProcessState_PROCESS_STATE_EXITED, ExitCode: 0}}})
}
func (g *sandboxGuest) ReadFile(r *guestpb.ReadFileRequest, s grpc.ServerStreamingServer[guestpb.ReadFileResponse]) error {
	g.mu.Lock()
	data := append([]byte(nil), g.files[guestID(s.Context())][r.Path]...)
	g.mu.Unlock()
	return s.Send(&guestpb.ReadFileResponse{Chunk: data})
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
func TestSharedSandboxMarkdownCoordinationAndFirstDispatchTools(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	agent := &toolAgent{}
	guest := &sandboxGuest{}
	remote, err := kagent.New(agentGateway(t, agent, guest.register))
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
	require.NoError(t, callTool(ctx, foreman, "br_create_work_item", map[string]any{"title": "Document", "description": "Write a small spec and push a branch", "repository": "demo"}, &created))
	cfg.Repositories["demo"].Sandbox.Template = "changed-after-creation"
	ready := make(chan struct{}, 1)
	agent.onSend = func(_ context.Context, r *a2a.SendMessageRequest) error {
		if r.Tenant == "briquettes/foreman" {
			select {
			case ready <- struct{}{}:
			default:
			}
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
		var written sandboxes.Written
		return callTool(ctx, expert, "br_write_sandbox_file", map[string]any{"path": "SPEC.md", "data_base64": base64.StdEncoding.EncodeToString([]byte("# Proposal\n"))}, &written)
	}
	var requested sandboxes.RequestResponse
	requestCtx, cancelRequest := context.WithCancel(ctx)
	require.NoError(t, callTool(requestCtx, foreman, "br_request_sandbox", map[string]any{}, &requested))
	cancelRequest()
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal("sandbox notice not received")
	}
	var snapshot sandboxes.Snapshot
	require.NoError(t, callTool(ctx, foreman, "br_get_sandbox", map[string]any{}, &snapshot))
	require.Equal(t, "ready", snapshot.Status)
	var sent experts.MessageResponse
	require.NoError(t, callTool(ctx, foreman, "br_send_spec_message", map[string]any{"message": "Write a proposal"}, &sent))
	require.NoError(t, callTool(ctx, foreman, "br_send_review_message", map[string]any{"message": "Review the proposal in the sandbox"}, &sent))
	agent.waitForAcceptance(t, sent.RequestID)
	var item workitems.WorkItem
	require.NoError(t, callTool(ctx, foreman, "br_get_work_item", map[string]any{}, &item))
	require.Equal(t, "ready", item.Sandbox.Status)
	reviewer, err := connectMCP(ctx, app.URL+"/mcp", item.Experts["review"].SessionID)
	require.NoError(t, err)
	defer reviewer.Close()
	var page sandboxes.FilePage
	require.NoError(t, callTool(ctx, reviewer, "br_read_sandbox_file", map[string]any{"path": "SPEC.md"}, &page))
	require.Equal(t, "1\t# Proposal\n", page.Text)
	require.NoError(t, callTool(ctx, foreman, "br_read_sandbox_file", map[string]any{"path": "SPEC.md"}, &page))
	require.Equal(t, "1\t# Proposal\n", page.Text)
	var largeWrite sandboxes.Written
	require.NoError(t, callTool(ctx, reviewer, "br_write_sandbox_file", map[string]any{"path": "large.md", "data_base64": base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", 1<<20)))}, &largeWrite))
	require.Equal(t, int64(1048576), largeWrite.BytesWritten)
	var process sandboxes.Process
	for _, argv := range [][]string{{"git", "switch", "-c", "docs/proposal"}, {"git", "add", "SPEC.md"}, {"git", "commit", "-m", "docs: add proposal"}, {"git", "push", "origin", "HEAD"}} {
		require.NoError(t, callTool(ctx, reviewer, "br_start_sandbox_process", map[string]any{"command": argv}, &process))
	}
	guest.mu.Lock()
	require.Len(t, guest.creates, 1)
	require.Equal(t, "markdown", guest.creates[0].SandboxTemplate.Name)
	require.Len(t, guest.commands, 1)
	for _, commands := range guest.commands {
		require.Equal(t, []string{"git", "clone", "--branch", "main", "--", "https://gateway.example/git/org/demo.git", "/data/workspace/repository"}, commands[0].Command)
		require.Equal(t, "/data/workspace/repository", commands[1].Cwd)
		require.Equal(t, []string{"git", "push", "origin", "HEAD"}, commands[4].Command)
	}
	guest.mu.Unlock()
	other, err := connectMCP(ctx, app.URL+"/mcp", "41924c9a-005f-46dc-a3a0-5b556bba721d")
	require.NoError(t, err)
	defer other.Close()
	require.NoError(t, callTool(ctx, other, "br_create_work_item", map[string]any{"title": "Other", "description": "Independent sandbox", "repository": "demo"}, &created))
	require.NoError(t, callTool(ctx, other, "br_request_sandbox", map[string]any{}, &requested))
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal("second sandbox notice not received")
	}
	require.NoError(t, callTool(ctx, other, "br_send_spec_message", map[string]any{"message": "Other proposal"}, &sent))
	agent.waitForAcceptance(t, sent.RequestID)
	var otherItem workitems.WorkItem
	require.NoError(t, callTool(ctx, other, "br_get_work_item", map[string]any{}, &otherItem))
	otherSpec, err := connectMCP(ctx, app.URL+"/mcp", otherItem.Experts["spec"].SessionID)
	require.NoError(t, err)
	defer otherSpec.Close()
	var written sandboxes.Written
	require.NoError(t, callTool(ctx, otherSpec, "br_write_sandbox_file", map[string]any{"path": "SPEC.md", "data_base64": base64.StdEncoding.EncodeToString([]byte("# Other\n"))}, &written))
	require.NoError(t, callTool(ctx, reviewer, "br_read_sandbox_file", map[string]any{"path": "SPEC.md"}, &page))
	require.Equal(t, "1\t# Proposal\n", page.Text)
	require.NoError(t, callTool(ctx, other, "br_read_sandbox_file", map[string]any{"path": "SPEC.md"}, &page))
	require.Equal(t, "1\t# Other\n", page.Text)
	for _, expert := range []*mcp.ClientSession{reviewer, otherSpec} {
		require.NoError(t, callTool(ctx, expert, "br_get_sandbox_process", map[string]any{"process_id": "same-process"}, &process))
	}
	guest.mu.Lock()
	require.Len(t, guest.processReads, 2)
	require.NotEqual(t, guest.processReads[0], guest.processReads[1])
	guest.mu.Unlock()
	require.NoError(t, callTool(ctx, other, "br_complete_work_item", map[string]any{"summary": "Other done"}, &otherItem))
	require.NoError(t, callTool(ctx, foreman, "br_complete_work_item", map[string]any{"summary": "Branch prepared"}, &item))
	require.Error(t, callTool(ctx, reviewer, "br_read_sandbox_file", map[string]any{"path": "SPEC.md"}, &page))
	require.Error(t, callTool(ctx, foreman, "br_read_sandbox_file", map[string]any{"path": "SPEC.md"}, &page))
}
