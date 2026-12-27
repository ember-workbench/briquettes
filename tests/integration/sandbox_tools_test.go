//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	guestfs "github.com/agent-substrate/env/guest/filesystem"
	guestprocess "github.com/agent-substrate/env/guest/process"
	guestpb "github.com/agent-substrate/env/proto/ateenv/v1alpha"
	"github.com/google/uuid"
	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ember-workbench/briquettes/internal/agents"
	agentdb "github.com/ember-workbench/briquettes/internal/agents/postgres"
	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/mcpserver"
	"github.com/ember-workbench/briquettes/internal/repositories"
	"github.com/ember-workbench/briquettes/internal/sandboxes"
	sandboxadapter "github.com/ember-workbench/briquettes/internal/sandboxes/kagent"
	"github.com/ember-workbench/briquettes/internal/sandboxes/sandboxexec"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

// sandboxGuest routes each sandbox to the actual upstream guest services.
// Paths are translated from the guest namespace to temporary test directories;
// the upstream filesystem service still enforces confinement. Only Git cloning
// is substituted, so no external repository or cluster is required.
type sandboxGuest struct {
	apiv1.UnimplementedSandboxServiceServer
	guestpb.UnimplementedProcessServiceServer
	guestpb.UnimplementedFileSystemServiceServer
	mu              sync.Mutex
	root            string
	boxes           map[string]*apiv1.Sandbox
	roots           map[string]string
	creates         []*apiv1.CreateSandboxRequest
	deletes         []string
	commands        map[string][]*guestpb.StartProcessRequest
	fileServices    map[string]*guestfs.Service
	processServices map[string]*guestprocess.Service
	trackers        []*guestprocess.Tracker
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
		g.commands = map[string][]*guestpb.StartProcessRequest{}
		g.fileServices = map[string]*guestfs.Service{}
		g.processServices = map[string]*guestprocess.Service{}
	}
	id := uuid.NewSHA1(uuid.NameSpaceURL, []byte(r.RequestId)).String()
	if g.boxes[id] == nil {
		root := filepath.Join(g.root, id)
		if err := os.MkdirAll(filepath.Join(root, "repository"), 0755); err != nil {
			return nil, err
		}
		cfg := guestprocess.DefaultConfig(filepath.Join(root, ".process-logs"))
		cfg.Workspace = root
		tracker, err := guestprocess.NewTracker(cfg)
		if err != nil {
			return nil, err
		}
		g.trackers = append(g.trackers, tracker)
		g.fileServices[id] = guestfs.NewService(guestfs.Config{RootDirectory: root})
		g.processServices[id] = guestprocess.NewService(tracker)
		g.creates = append(g.creates, r)
		g.boxes[id] = &apiv1.Sandbox{Id: id, State: apiv1.RuntimeState_RUNTIME_STATE_READY, Operation: apiv1.RuntimeOperation_RUNTIME_OPERATION_NONE, ExpiresAt: timestamppb.New(time.Now().Add(time.Hour))}
		g.roots[id] = root
	}
	return &apiv1.CreateSandboxResponse{Sandbox: g.boxes[id]}, nil
}
func (g *sandboxGuest) GetSandbox(_ context.Context, r *apiv1.GetSandboxRequest) (*apiv1.GetSandboxResponse, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.boxes[r.SandboxId] == nil {
		return nil, status.Error(codes.NotFound, "sandbox absent")
	}
	return &apiv1.GetSandboxResponse{Sandbox: g.boxes[r.SandboxId]}, nil
}

// DeleteSandbox substitutes provider environment destruction; it verifies routing
// and confirmation only. Guest process/file lifetime is owned by fixture teardown.
func (g *sandboxGuest) DeleteSandbox(_ context.Context, r *apiv1.DeleteSandboxRequest) (*apiv1.DeleteSandboxResponse, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.boxes[r.SandboxId] == nil {
		return nil, status.Error(codes.NotFound, "sandbox absent")
	}
	g.deletes = append(g.deletes, r.SandboxId)
	delete(g.boxes, r.SandboxId)
	return &apiv1.DeleteSandboxResponse{Sandbox: &apiv1.Sandbox{Id: r.SandboxId, State: apiv1.RuntimeState_RUNTIME_STATE_DELETED, Operation: apiv1.RuntimeOperation_RUNTIME_OPERATION_NONE}}, nil
}

func guestID(ctx context.Context) string {
	md, _ := metadata.FromIncomingContext(ctx)
	return md.Get("kagent-sandbox-id")[0]
}
func guestPath(root, name string) string {
	clean := filepath.Clean(name)
	if clean == "/data/workspace" {
		return root
	}
	if strings.HasPrefix(clean, "/data/workspace/") {
		return filepath.Join(root, strings.TrimPrefix(clean, "/data/workspace/"))
	}
	return name
}
func (g *sandboxGuest) StartProcess(ctx context.Context, r *guestpb.StartProcessRequest) (*guestpb.Process, error) {
	g.mu.Lock()
	id := guestID(ctx)
	g.commands[id] = append(g.commands[id], r)
	service := g.processServices[id]
	root := g.roots[id]
	g.mu.Unlock()
	if r.Command[0] == "git" && len(r.Command) > 1 && r.Command[1] == "clone" {
		return &guestpb.Process{ProcessId: "clone", State: guestpb.ProcessState_PROCESS_STATE_RUNNING}, nil
	}
	mapped := proto.Clone(r).(*guestpb.StartProcessRequest)
	mapped.Cwd = guestPath(root, r.Cwd)
	for i, arg := range mapped.Command {
		mapped.Command[i] = guestPath(root, arg)
	}
	return service.StartProcess(ctx, mapped)
}
func (g *sandboxGuest) SignalProcess(ctx context.Context, r *guestpb.SignalProcessRequest) (*guestpb.Process, error) {
	g.mu.Lock()
	service := g.processServices[guestID(ctx)]
	g.mu.Unlock()
	return service.SignalProcess(ctx, r)
}
func (g *sandboxGuest) GetProcess(ctx context.Context, r *guestpb.GetProcessRequest) (*guestpb.Process, error) {
	g.mu.Lock()
	service := g.processServices[guestID(ctx)]
	g.mu.Unlock()
	return service.GetProcess(ctx, r)
}
func (g *sandboxGuest) StreamProcessOutput(r *guestpb.StreamProcessOutputRequest, s grpc.ServerStreamingServer[guestpb.ProcessOutput]) error {
	if r.ProcessId == "clone" {
		return s.Send(&guestpb.ProcessOutput{Output: &guestpb.ProcessOutput_Exit{Exit: &guestpb.Process{State: guestpb.ProcessState_PROCESS_STATE_EXITED, ExitCode: 0}}})
	}
	g.mu.Lock()
	service := g.processServices[guestID(s.Context())]
	g.mu.Unlock()
	return service.StreamProcessOutput(r, s)
}
func (g *sandboxGuest) ReadFile(r *guestpb.ReadFileRequest, s grpc.ServerStreamingServer[guestpb.ReadFileResponse]) error {
	g.mu.Lock()
	id := guestID(s.Context())
	root := g.roots[id]
	service := g.fileServices[id]
	g.mu.Unlock()
	mapped := proto.Clone(r).(*guestpb.ReadFileRequest)
	mapped.Path = guestPath(root, r.Path)
	return service.ReadFile(mapped, s)
}

type guestWriteStream struct {
	grpc.ClientStreamingServer[guestpb.WriteFileRequest, guestpb.WriteFileResponse]
	root string
}

func (s *guestWriteStream) Recv() (*guestpb.WriteFileRequest, error) {
	r, err := s.ClientStreamingServer.Recv()
	if err != nil {
		return nil, err
	}
	if r.Path != "" {
		r.Path = guestPath(s.root, r.Path)
	}
	return r, nil
}
func (g *sandboxGuest) WriteFile(s grpc.ClientStreamingServer[guestpb.WriteFileRequest, guestpb.WriteFileResponse]) error {
	g.mu.Lock()
	id := guestID(s.Context())
	root := g.roots[id]
	service := g.fileServices[id]
	g.mu.Unlock()
	return service.WriteFile(&guestWriteStream{ClientStreamingServer: s, root: root})
}
func (g *sandboxGuest) close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, tracker := range g.trackers {
		tracker.Close()
	}
}
func callTextTool(ctx context.Context, c *mcp.ClientSession, name string, args any) (string, error) {
	r, err := c.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return "", err
	}
	if r.IsError {
		var details []string
		for _, content := range r.Content {
			if text, ok := content.(*mcp.TextContent); ok {
				details = append(details, text.Text)
			}
		}
		return "", fmt.Errorf("tool error: %s", strings.Join(details, "\n"))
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
	t.Cleanup(guest.close)
	remote, err := kagent.NewConnections(agentGateway(t, agent, guest.register))
	require.NoError(t, err)
	defer remote.Close()
	pool := poolWithRoster(t, testConfig())
	cfg := testConfig()
	cfg.Repositories["demo"] = testRepository{URL: "https://gateway.example/git/org/demo.git", Team: "delivery", Sandbox: "markdown"}
	service := startService(t, pool, cfg, remote)

	handler, err := fixtureHTTP(service, mcpserver.New(service.tools(), fixtureActor))
	require.NoError(t, err)
	app := httptest.NewServer(handler)
	defer app.Close()
	created := createTestWorkItem(t, ctx, service, "Document", "Write a proposal")
	// Reassign the repository before preparation. The work item uses its retained template.
	repo, err := service.Config.Get(ctx, "demo")
	require.NoError(t, err)
	alternate := uuid.New()
	require.NoError(t, agents.NewService(config.DefaultNamespace, agentdb.NewRepository(pool), service.Transactions).ApplySandboxTemplate(ctx, "alternate", &agents.SandboxTemplate{ID: alternate, Readiness: agents.Ready}))
	require.NoError(t, service.Config.Assign(ctx, "demo", repositories.Assignment{TeamID: repo.TeamID, SandboxTemplateID: &alternate}, repo.AssignmentVersion))

	foreman, err := connectMCP(ctx, app.URL+"/mcp", created.Foreman.SessionID)
	require.NoError(t, err)
	defer foreman.Close()
	ready := make(chan struct{}, 2)
	agent.onSend = func(_ context.Context, r *a2a.SendMessageRequest) error {
		if r.Tenant == "briquettes/foreman" {
			ready <- struct{}{}
			return nil
		}
		if r.Tenant != "briquettes/spec" {
			return nil
		}
		expert, err := connectAgent(ctx, app.URL+"/mcp", r.Message.ContextID, "spec")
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
	var sent messageResponse
	require.NoError(t, callTool(ctx, foreman, "br_send_expert_message", map[string]any{"expert_id": "spec", "message": "Write a proposal"}, &sent))
	require.NoError(t, callTool(ctx, foreman, "br_send_expert_message", map[string]any{"expert_id": "review", "message": "Review it"}, &sent))
	agent.waitForAcceptance(t, ctx, sent.DelegationID)
	var item workitems.Detail
	require.NoError(t, callTool(ctx, foreman, "br_get_work_item", map[string]any{}, &item))
	reviewer, err := connectAgent(ctx, app.URL+"/mcp", item.Experts["review"].SessionID, "review")
	require.NoError(t, err)
	defer reviewer.Close()
	text, err := callTextTool(ctx, reviewer, "br_sandbox_read_file", map[string]any{"file_path": "SPEC.md"})
	require.NoError(t, err)
	require.Equal(t, "     1|# Proposal", text)
	text, err = callTextTool(ctx, foreman, "br_sandbox_list_files", map[string]any{})
	require.NoError(t, err)
	require.Contains(t, text, "SPEC.md")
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
	_, err = callTextTool(ctx, reviewer, "br_sandbox_write_file", map[string]any{"file_path": "full-read.txt", "content": strings.Repeat("source line\n", 10000)})
	require.NoError(t, err)
	text, err = callTextTool(ctx, reviewer, "br_sandbox_read_file", map[string]any{"file_path": "full-read.txt", "limit": 10000})
	require.NoError(t, err)
	require.LessOrEqual(t, len(text), 32768)
	nextOffset := strings.Count(text, "source line") + 1
	require.Contains(t, text, fmt.Sprintf("[continue with offset=%d]", nextOffset))
	text, err = callTextTool(ctx, reviewer, "br_sandbox_read_file", map[string]any{"file_path": "full-read.txt", "offset": nextOffset, "limit": 1})
	require.NoError(t, err)
	require.Equal(t, fmt.Sprintf("%6d|source line", nextOffset), text)

	text, err = callTextTool(ctx, reviewer, "br_sandbox_bash", map[string]any{"command": "head -c 100000 /dev/zero | tr '\\0' x; printf done > finished"})
	require.NoError(t, err)
	var command sandboxexec.CommandResult
	require.NoError(t, json.Unmarshal([]byte(text), &command))
	require.True(t, command.MoreOutput)
	require.Len(t, command.Output, 65536)
	var combined strings.Builder
	combined.WriteString(command.Output)
	for command.Status != "exited" || command.MoreOutput {
		text, err = callTextTool(ctx, reviewer, "br_sandbox_read_command", map[string]any{"handle": command.Handle, "stdout_offset": command.StdoutOffset, "stderr_offset": command.StderrOffset})
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal([]byte(text), &command))
		combined.WriteString(command.Output)
	}
	require.Equal(t, strings.Repeat("x", 100000), combined.String())
	require.NotNil(t, command.ExitCode)
	require.Zero(t, *command.ExitCode)
	text, err = callTextTool(ctx, reviewer, "br_sandbox_read_file", map[string]any{"file_path": "finished"})
	require.NoError(t, err)
	require.Contains(t, text, "done")
	text, err = callTextTool(ctx, reviewer, "br_sandbox_bash", map[string]any{"command": "printf diagnostic >&2; exit 7"})
	require.NoError(t, err)
	require.Contains(t, text, "exit code 7")
	require.Contains(t, text, "diagnostic")
	text, err = callTextTool(ctx, reviewer, "br_sandbox_grep_file", map[string]any{"path": "SPEC.md", "pattern": "missing match"})
	require.NoError(t, err)
	require.Equal(t, "no matches found", text)
	text, err = callTextTool(ctx, reviewer, "br_sandbox_write_file", map[string]any{"file_path": "$(touch injected)'file", "content": "literal"})
	require.NoError(t, err)
	require.Contains(t, text, "Successfully wrote")
	text, err = callTextTool(ctx, reviewer, "br_sandbox_read_file", map[string]any{"file_path": "$(touch injected)'file"})
	require.NoError(t, err)
	require.Contains(t, text, "literal")
	_, err = callTextTool(ctx, reviewer, "br_sandbox_write_file", map[string]any{"file_path": "/tmp/rejected-sandbox-write", "content": "outside"})
	require.ErrorContains(t, err, "outside sandbox root directory", "the actual guest must reject writes outside its file root")

	guest.mu.Lock()
	require.Len(t, guest.creates, 1)
	require.Equal(t, "markdown", guest.creates[0].SandboxTemplate.Name)
	require.NotNil(t, guest.creates[0].Ttl)
	require.Equal(t, int64(86400), guest.creates[0].Ttl.Seconds)
	require.Zero(t, guest.creates[0].Ttl.Nanos)
	for _, commands := range guest.commands {
		require.Equal(t, []string{"git", "clone", "--branch", "main", "--", "https://gateway.example/git/org/demo.git", "/data/workspace/repository"}, commands[0].Command)
	}
	for _, root := range guest.roots {
		require.NoFileExists(t, filepath.Join(root, "repository", "injected"))
		_, statErr := os.Stat(filepath.Join(root, ".briquettes"))
		require.True(t, os.IsNotExist(statErr), "no helper/request directory may be created")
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
	otherCreated := createTestWorkItem(t, ctx, service, "Other", "Separate sandbox")
	other, err = connectMCP(ctx, app.URL+"/mcp", otherCreated.Foreman.SessionID)
	require.NoError(t, err)
	defer other.Close()
	require.NoError(t, callTool(ctx, other, "br_request_sandbox", map[string]any{}, &requested))
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal("no second notice")
	}
	text, err = callTextTool(ctx, other, "br_sandbox_read_file", map[string]any{"file_path": "SPEC.md"})
	require.Error(t, err)
	guest.mu.Lock()
	require.Empty(t, guest.deletes, "expert completion while the item is open keeps the shared sandbox")
	guest.mu.Unlock()
	require.NoError(t, callTool(ctx, foreman, "br_complete_work_item", map[string]any{"summary": "Reviewed"}, &item))
	require.Eventually(t, func() bool {
		current, err := service.GetWorkItem(ctx, workitems.ID(item.ID))
		return err == nil && current.Sandbox.Status == "deleted"
	}, 5*time.Second, 10*time.Millisecond)

	require.NoError(t, callTool(ctx, foreman, "br_get_work_item", map[string]any{}, &item))
	require.Equal(t, "completed", item.Status)
	require.Equal(t, "deleted", item.Sandbox.Status)
	guest.mu.Lock()
	require.Len(t, guest.deletes, 1)
	require.Len(t, guest.boxes, 1, "the other open item's sandbox remains")
	deletedID := guest.deletes[0]
	guest.mu.Unlock()
	body, err := json.Marshal(item)
	require.NoError(t, err)
	require.NotContains(t, string(body), deletedID)
	require.NoError(t, callTool(ctx, foreman, "br_complete_work_item", map[string]any{"summary": "Reviewed"}, &item))
	require.Equal(t, "deleted", item.Sandbox.Status)

	_, err = callTextTool(ctx, reviewer, "br_sandbox_read_file", map[string]any{"file_path": "SPEC.md"})
	require.Error(t, err)
}

func TestNativeGuestCommandHandlesAndCleanup(t *testing.T) {
	guest := &sandboxGuest{root: t.TempDir()}
	t.Cleanup(guest.close)
	gateway := agentGateway(t, &toolAgent{}, guest.register)
	remote, err := kagent.NewConnections(gateway)
	require.NoError(t, err)
	defer remote.Close()
	runtime := sandboxadapter.NewRuntime("briquettes", remote.Sandboxes())
	tools := sandboxadapter.NewTools(remote.Sandboxes())
	box, err := runtime.Create(t.Context(), sandboxes.CreateRequest{RequestID: "native-lifecycle", Template: "test"})
	require.NoError(t, err)
	workspace := "/data/workspace/repository"
	guest.mu.Lock()
	root := filepath.Join(guest.roots[string(box.ID)], "repository")
	guest.mu.Unlock()

	out, err := tools.ExecuteTool(t.Context(), string(box.ID), workspace, "bash", []byte(`{"command":"printf first; sleep 1; printf second; sleep 60","wait_seconds":0}`))
	require.NoError(t, err)
	var command sandboxexec.CommandResult
	require.NoError(t, json.Unmarshal([]byte(out), &command))
	require.Equal(t, "running", command.Status)
	handle := command.Handle
	// A new API client can observe the returned handle without starting work.
	replacement, err := kagent.NewConnections(gateway)
	require.NoError(t, err)
	defer replacement.Close()
	replacementTools := sandboxadapter.NewTools(replacement.Sandboxes())
	var combined strings.Builder
	combined.WriteString(command.Output)
	args, err := json.Marshal(sandboxexec.ReadCommandRequest{Handle: handle, StdoutOffset: command.StdoutOffset, StderrOffset: command.StderrOffset})
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	out, err = replacementTools.ExecuteTool(ctx, string(box.ID), workspace, "read_command", args)
	cancel()
	require.ErrorIs(t, err, context.DeadlineExceeded)
	// Re-read from the acknowledged offsets: an interrupted response cannot
	// consume output for a later caller.
	var observed sandboxexec.CommandResult
	require.Eventually(t, func() bool {
		zero := 0
		args, err = json.Marshal(sandboxexec.ReadCommandRequest{Handle: handle, StdoutOffset: command.StdoutOffset, StderrOffset: command.StderrOffset, WaitSeconds: &zero})
		require.NoError(t, err)
		out, err = replacementTools.ExecuteTool(t.Context(), string(box.ID), workspace, "read_command", args)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal([]byte(out), &observed))
		return strings.Contains(command.Output+observed.Output, "firstsecond")
	}, 3*time.Second, 20*time.Millisecond)
	combined.WriteString(observed.Output)
	require.Equal(t, "firstsecond", combined.String())
	require.Equal(t, "running", observed.Status)

	other, err := runtime.Create(t.Context(), sandboxes.CreateRequest{RequestID: "other", Template: "test"})
	require.NoError(t, err)
	_, err = tools.ExecuteTool(t.Context(), string(other.ID), workspace, "read_command", args)
	require.ErrorContains(t, err, "does not belong")
	args, err = json.Marshal(sandboxexec.CommandRequest{Handle: handle})
	require.NoError(t, err)
	out, err = replacementTools.ExecuteTool(t.Context(), string(box.ID), workspace, "cancel_command", args)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(out), &observed))
	require.Equal(t, "exited", observed.Status)
	require.NotNil(t, observed.ExitCode)
	require.NotZero(t, *observed.ExitCode)
	guest.mu.Lock()
	// Observation and cancellation never start another native process.
	require.Len(t, guest.commands[string(box.ID)], 1)
	userStarts := 0
	for _, r := range guest.commands[string(box.ID)] {
		if len(r.Command) > 0 && r.Command[len(r.Command)-1] == "printf first; sleep 1; printf second; sleep 60" {
			userStarts++
			require.Nil(t, r.Timeout, "inherit the existing guest watchdog")
		}
	}
	guest.mu.Unlock()
	require.Equal(t, 1, userStarts)
	require.NoDirExists(t, filepath.Join(root, "..", ".mr-commands"))

	t.Run("normal return cleans children", func(t *testing.T) {
		out, err := tools.ExecuteTool(t.Context(), string(box.ID), workspace, "bash", []byte(`{"command":"(sleep 0.4; printf leaked > return-leak) & printf done"}`))
		require.NoError(t, err)
		require.Equal(t, "done", out)
		time.Sleep(600 * time.Millisecond)
		require.NoFileExists(t, filepath.Join(root, "return-leak"))
	})
}
