//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2agrpc/v1"
	"github.com/a2aproject/a2a-go/v2/a2asrv"
	"github.com/google/uuid"
	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/auth/signedtoken"
	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/conversations"
	chatadapter "github.com/ember-workbench/briquettes/internal/conversations/kagent"
	"github.com/ember-workbench/briquettes/internal/delegations"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/mcpserver"
	"github.com/ember-workbench/briquettes/internal/server"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/tests/fixtures/briquetteshttp"
)

const foremanSession = "8ea51fb9-ef91-44f3-b27e-617266c69a5d"

func fixtureHTTP(service *testApp, mcp http.Handler, options ...server.Options) (http.Handler, error) {
	var opts server.Options
	if len(options) != 0 {
		opts = options[0]
	}
	opts.Catalog = service.Config
	opts.Surface, opts.Browser = server.BrowserSurface, briquetteshttp.Browser{}
	opts.Commands, opts.Queries = service.Service, service.Queries
	browserHandler, err := server.New(nil, opts)
	if err != nil {
		return nil, err
	}
	machine, err := server.New(mcp, server.Options{Surface: server.MachineSurface, Responses: service.Experts, Callback: briquetteshttp.Callback{}})
	if err != nil {
		return nil, err
	}
	return briquetteshttp.Combine(browserHandler, machine), nil
}

type actorTransport struct{ sessionID, agent string }

const fixtureActorHeader = "X-Test-Actor-Session"

func fixtureActor(_ context.Context, headers http.Header) (actors.Actor, error) {
	id := headers.Get(fixtureActorHeader)
	if !workitems.ValidSessionID(id) {
		return actors.Actor{}, signedtoken.ErrInvalid
	}
	return testAgent(id, headers.Get("X-Test-Agent")), nil
}
func testAgent(sessionID, name string) actors.Actor {
	return actors.Actor{ID: "foreman-actor", Name: "session-" + sessionID, Agent: &actors.AgentSession{Name: name, SessionID: sessionID}}
}

func (a actorTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("X-Test-Agent", a.agent)
	r.Header.Set(fixtureActorHeader, a.sessionID)
	return http.DefaultTransport.RoundTrip(r)
}
func connectMCP(ctx context.Context, endpoint, sessionID string) (*mcp.ClientSession, error) {
	return connectAgent(ctx, endpoint, sessionID, "foreman")
}
func connectAgent(ctx context.Context, endpoint, sessionID, agent string) (*mcp.ClientSession, error) {
	c := mcp.NewClient(&mcp.Implementation{Name: "integration", Version: "1"}, nil)
	return c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: &http.Client{Transport: actorTransport{sessionID, agent}}}, nil)
}
func callTool(ctx context.Context, c *mcp.ClientSession, name string, args any, target any) error {
	result, err := c.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return err
	}
	if result.IsError {
		return fmt.Errorf("tool %s failed: %v", name, result.Content)
	}
	body, err := json.Marshal(result.StructuredContent)
	if err != nil {
		return err
	}
	return json.Unmarshal(body, target)
}

// toolAgent is an in-process A2A server. It creates a new session only when the
// incoming context is empty, so the test cannot accidentally conceal lost reuse.
type toolAgent struct {
	a2asrv.RequestHandler
	apiv1.UnimplementedSessionServiceServer
	mu              sync.Mutex
	tasks           map[string]map[a2a.TaskID]*a2a.Task
	sessions        map[string]*apiv1.ResourceReference
	sessionUIDs     map[string]uuid.UUID
	accepted        map[string]a2a.TaskID
	acceptedChanged chan struct{}
	reads           int
	requests        []*a2a.SendMessageRequest
	onSend          func(context.Context, *a2a.SendMessageRequest) error
	expertTenants   map[string]bool
}

func (a *toolAgent) acceptsTenant(tenant string) bool {
	if tenant == "briquettes/foreman" {
		return true
	}
	if a.expertTenants != nil {
		return a.expertTenants[tenant]
	}
	switch tenant {
	case "briquettes/spec", "briquettes/implement", "briquettes/review", "briquettes/platform":
		return true
	default:
		return false
	}
}

func (a *toolAgent) SendMessage(ctx context.Context, r *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
	if !a.acceptsTenant(r.Tenant) || r.Config == nil || !r.Config.ReturnImmediately || r.Config.PushConfig != nil {
		return nil, a2a.ErrInvalidParams
	}
	if a.onSend != nil {
		if err := a.onSend(ctx, r); err != nil {
			return nil, err
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	sessionID := r.Message.ContextID
	if sessionID == "" {
		sessionID = "expert-session-" + r.Message.ID
	}
	if a.tasks == nil {
		a.tasks = map[string]map[a2a.TaskID]*a2a.Task{}
	}
	if a.tasks[r.Tenant] == nil {
		a.tasks[r.Tenant] = map[a2a.TaskID]*a2a.Task{}
	}
	task := &a2a.Task{ID: a2a.TaskID(fmt.Sprintf("task-%d", len(a.tasks[r.Tenant])+1)), ContextID: sessionID, Status: a2a.TaskStatus{State: a2a.TaskStateWorking}, History: []*a2a.Message{r.Message}}
	if r.Message.TaskID != "" {
		existing := a.tasks[r.Tenant][r.Message.TaskID]
		if existing == nil || existing.ContextID != sessionID || existing.Status.State.Terminal() {
			return nil, a2a.ErrInvalidParams
		}
		copy := *existing
		copy.History = append(append([]*a2a.Message{}, existing.History...), r.Message)
		copy.Status = a2a.TaskStatus{State: a2a.TaskStateWorking}
		task = &copy
	}
	a.tasks[r.Tenant][task.ID] = task
	if a.accepted == nil {
		a.accepted = make(map[string]a2a.TaskID)
	}
	a.accepted[r.Message.ID] = task.ID
	if a.acceptedChanged != nil {
		close(a.acceptedChanged)
		a.acceptedChanged = nil
	}
	a.requests = append(a.requests, r)
	return task, nil
}
func (a *toolAgent) GetTask(_ context.Context, r *a2a.GetTaskRequest) (*a2a.Task, error) {
	if !a.acceptsTenant(r.Tenant) {
		return nil, a2a.ErrTaskNotFound
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reads++
	task, ok := a.tasks[r.Tenant][r.ID]
	if !ok {
		return nil, a2a.ErrTaskNotFound
	}
	return task, nil
}
func (a *toolAgent) waitForAcceptance(t *testing.T, ctx context.Context, responseID string) {
	t.Helper()
	a.waitForSend(t, ctx, responseID, func() bool { return a.accepted[responseID] != "" })
}

// waitForSend checks ready under the same lock that publishes a provider acknowledgement.
func (a *toolAgent) waitForSend(t *testing.T, ctx context.Context, responseID string, ready func() bool) {
	t.Helper()
	for {
		a.mu.Lock()
		if ready() {
			a.mu.Unlock()
			return
		}
		if a.acceptedChanged == nil {
			a.acceptedChanged = make(chan struct{})
		}
		changed := a.acceptedChanged
		a.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			t.Fatalf("waiting for acceptance of %s: %v", responseID, ctx.Err())
		}
	}
}

func (a *toolAgent) finishFor(t *testing.T, ctx context.Context, agentName, responseID, answer string) {
	t.Helper()
	a.waitForAcceptance(t, ctx, responseID)
	a.mu.Lock()
	defer a.mu.Unlock()
	tasks := a.tasks["briquettes/"+agentName]
	task := *tasks[a.accepted[responseID]]
	task.Status.State = a2a.TaskStateCompleted
	task.Artifacts = []*a2a.Artifact{{ID: "answer", Parts: []*a2a.Part{a2a.NewTextPart(answer)}}}
	tasks[task.ID] = &task
}
func agentGateway(t *testing.T, agent *toolAgent, register ...func(*grpc.Server)) string {
	t.Helper()
	grpcServer := grpc.NewServer()
	a2agrpc.NewHandler(agent).RegisterWith(grpcServer)
	apiv1.RegisterSessionServiceServer(grpcServer, agent)
	for _, registration := range register {
		registration(grpcServer)
	}
	gateway := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor == 2 {
			grpcServer.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	}))
	gateway.Config.Protocols = new(http.Protocols)
	gateway.Config.Protocols.SetHTTP1(true)
	gateway.Config.Protocols.SetUnencryptedHTTP2(true)
	gateway.Start()
	t.Cleanup(gateway.Close)
	t.Cleanup(grpcServer.Stop)
	return gateway.URL
}
func testConfig() *config.Config {
	bindings := map[string]config.Expert{}
	for _, id := range []string{"spec", "implement", "review", "platform"} {
		bindings[id] = config.Expert{Description: "Consult " + id}
	}
	return &config.Config{Teams: map[string]config.Team{"delivery": {Name: "Delivery", Foreman: "foreman", Experts: bindings}}, Repositories: map[string]config.RepositoryConfig{"demo": {URL: "https://github.com/example/demo.git", Team: "delivery"}}}
}

func TestForemanMessageResponseAndCompletion(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	notices := make(chan *a2a.Message, 1)
	agent := &toolAgent{onSend: func(ctx context.Context, r *a2a.SendMessageRequest) error {
		if r.Tenant == "briquettes/foreman" {
			select {
			case notices <- r.Message:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	}}
	remote, err := kagent.NewConnections(agentGateway(t, agent))
	require.NoError(t, err)
	defer remote.Close()
	pool := poolWithRoster(t, testConfig())
	service := startService(t, pool, testConfig(), remote)
	handler, err := fixtureHTTP(service, mcpserver.New(service.tools(), fixtureActor))
	require.NoError(t, err)
	app := httptest.NewServer(handler)
	defer app.Close()
	foreman, err := connectMCP(ctx, app.URL+"/mcp", foremanSession)
	require.NoError(t, err)
	defer foreman.Close()
	var sent messageResponse
	require.Error(t, callTool(ctx, foreman, "br_send_expert_message", map[string]any{"expert_id": "spec", "message": "Too early"}, &sent))
	agent.mu.Lock()
	require.Empty(t, agent.requests)
	agent.mu.Unlock()
	created := createTestWorkItem(t, ctx, service, "Messaging", "Get an expert answer")
	foremanSession := created.Foreman.SessionID
	foreman, err = connectMCP(ctx, app.URL+"/mcp", foremanSession)
	require.NoError(t, err)
	defer foreman.Close()
	require.NotEmpty(t, created.ID)
	require.NoError(t, callTool(ctx, foreman, "br_send_expert_message", map[string]any{"expert_id": "spec", "message": "Say hello in ordinary prose"}, &sent))
	first := sent.DelegationID
	require.NotEmpty(t, first)
	var item workitems.Detail
	require.NoError(t, callTool(ctx, foreman, "br_get_work_item", map[string]any{}, &item))
	require.Equal(t, foremanSession, item.Foreman.SessionID)
	require.Equal(t, first, item.Experts["spec"].Delegations[0].DelegationID)
	require.Equal(t, "demo", item.Repository.Name)
	var response delegations.Response
	require.NoError(t, callTool(ctx, foreman, "br_get_expert_response", map[string]any{"delegation_id": first}, &response))
	require.Equal(t, "pending", response.Status)
	require.Empty(t, response.Response)
	agent.waitForAcceptance(t, ctx, first)
	agent.mu.Lock()
	nativeID := agent.accepted[first]
	tasks := agent.tasks["briquettes/spec"]
	task := *tasks[nativeID]
	task.Status = a2a.TaskStatus{
		State:   a2a.TaskStateInputRequired,
		Message: a2a.NewMessage(a2a.MessageRoleAgent, a2a.NewTextPart("Which greeting should I use?")),
	}
	tasks[nativeID] = &task
	agent.mu.Unlock()

	body := fmt.Sprintf(`{"statusUpdate":{"taskId":%q,"contextId":%q,"status":{"state":"TASK_STATE_INPUT_REQUIRED"}}}`, nativeID, task.ContextID)
	callback, err := http.NewRequestWithContext(ctx, http.MethodPost, app.URL+"/api/work-items/"+created.ID+"/delegations/"+first+"/responses", strings.NewReader(body))
	require.NoError(t, err)
	callback.Header.Set("Content-Type", "application/json")
	receipt, err := app.Client().Do(callback)
	require.NoError(t, err)
	require.NoError(t, receipt.Body.Close())
	require.Equal(t, http.StatusNoContent, receipt.StatusCode)
	var taskIDFromNotice string
	select {
	case notice := <-notices:
		require.Equal(t, foremanSession, notice.ContextID)
		match := regexp.MustCompile(`delegation_id "([^"]+)" has a response available\. Read it using br_get_expert_response`).FindStringSubmatch(notice.Parts[0].Text())
		require.Len(t, match, 2, notice.Parts[0].Text())
		taskIDFromNotice = match[1]
		require.Equal(t, first, taskIDFromNotice)
	case <-ctx.Done():
		t.Fatal("no response-ready notice received")
	}
	require.NoError(t, callTool(ctx, foreman, "br_get_expert_response", map[string]any{"delegation_id": taskIDFromNotice}, &response))
	require.Equal(t, "needs_input", response.Status)
	require.Equal(t, "Which greeting should I use?", response.Response)
	require.NoError(t, callTool(ctx, foreman, "br_send_expert_message", map[string]any{"expert_id": "spec", "delegation_id": taskIDFromNotice, "message": "Use hello"}, &sent))
	require.Equal(t, first, sent.DelegationID)
	agent.waitForSend(t, ctx, first, func() bool {
		return len(agent.tasks["briquettes/spec"][nativeID].History) == 2
	})
	agent.finishFor(t, ctx, "spec", first, "Hello foreman. This answer is not JSON.")
	require.NoError(t, callTool(ctx, foreman, "br_get_expert_response", map[string]any{"delegation_id": first}, &response))
	require.Equal(t, "completed", response.Status)

	// A fresh application/MCP transport uses the same durable references.
	changedConfig := testConfig()
	delete(changedConfig.Teams["delivery"].Experts, "spec")
	changedConfig.Teams["delivery"].Experts["changed-spec"] = config.Expert{Description: "New guidance"}
	recovered := startService(t, pool, changedConfig, remote)
	recoveredHandler, err := fixtureHTTP(recovered, mcpserver.New(recovered.tools(), fixtureActor))
	require.NoError(t, err)
	restarted := httptest.NewServer(recoveredHandler)
	defer restarted.Close()
	resumed, err := connectMCP(ctx, restarted.URL+"/mcp", foremanSession)
	require.NoError(t, err)
	defer resumed.Close()
	require.NoError(t, callTool(ctx, resumed, "br_send_expert_message", map[string]any{"expert_id": "spec", "message": "Now say goodbye"}, &sent))
	second := sent.DelegationID
	require.NotEqual(t, first, second)
	agent.finishFor(t, ctx, "spec", second, "Goodbye.")
	require.NoError(t, callTool(ctx, resumed, "br_get_expert_response", map[string]any{"delegation_id": first}, &response))
	require.Equal(t, "Hello foreman. This answer is not JSON.", response.Response)
	require.Error(t, callTool(ctx, resumed, "br_get_expert_response", map[string]any{"delegation_id": "unknown"}, &response))
	require.NoError(t, callTool(ctx, resumed, "br_get_work_item", map[string]any{}, &item))
	require.Equal(t, "open", item.Status)
	require.Len(t, item.Experts["spec"].Delegations, 2)
	agent.mu.Lock()
	var expertSends []*a2a.Message
	for _, request := range agent.requests {
		if request.Tenant == "briquettes/spec" {
			expertSends = append(expertSends, request.Message)
		}
	}
	agent.mu.Unlock()
	require.Len(t, expertSends, 3)
	for _, message := range expertSends {
		require.Equal(t, item.Experts["spec"].SessionID, message.ContextID)
	}
	require.Equal(t, "Say hello in ordinary prose", expertSends[0].Parts[0].Text())
	require.Equal(t, nativeID, expertSends[1].TaskID)
	require.Equal(t, "Use hello", expertSends[1].Parts[0].Text())
	require.Equal(t, "Now say goodbye", expertSends[2].Parts[0].Text())
	complete := map[string]any{"summary": "Received the requested answers"}
	require.NoError(t, callTool(ctx, resumed, "br_complete_work_item", complete, &item))
	require.Equal(t, "completed", item.Status)
	require.NoError(t, callTool(ctx, resumed, "br_complete_work_item", complete, &item))
	require.Error(t, callTool(ctx, resumed, "br_send_expert_message", map[string]any{"expert_id": "spec", "message": "After completion"}, &sent))
	require.NoError(t, callTool(ctx, resumed, "br_get_expert_response", map[string]any{"delegation_id": second}, &response))
	require.Equal(t, "Goodbye.", response.Response)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, app.URL+"/api/work-items/"+created.ID, nil)
	require.NoError(t, err)
	result, err := app.Client().Do(request)
	require.NoError(t, err)
	var wire map[string]any
	require.NoError(t, json.NewDecoder(result.Body).Decode(&wire))
	require.NoError(t, result.Body.Close())
	require.Equal(t, 200, result.StatusCode)
	require.NotContains(t, wire, "history")
	require.NotContains(t, wire, "request")
	require.Equal(t, foremanSession, wire["foreman"].(map[string]any)["session_id"])
}

func (a *toolAgent) CreateSession(_ context.Context, r *apiv1.CreateSessionRequest) (*apiv1.CreateSessionResponse, error) {
	id := uuid.NewSHA1(uuid.NameSpaceURL, []byte(r.RequestId)).String()
	a.mu.Lock()
	if a.sessions == nil {
		a.sessions = map[string]*apiv1.ResourceReference{}
	}
	a.sessions[id] = r.Agent
	uid, ok := a.sessionUIDs[r.Agent.Name]
	a.mu.Unlock()
	if !ok {
		uid = fixtureAgentID(r.Agent.Name)
	}
	return &apiv1.CreateSessionResponse{Session: &apiv1.Session{
		Id: id, Agent: &apiv1.AgentProvenance{Ref: r.Agent, Uid: uid.String()}, PreparedRevision: "pinned-" + r.Agent.Name, AvailableRevision: "newer",
	}}, nil
}

func (a *toolAgent) GetSession(_ context.Context, r *apiv1.GetSessionRequest) (*apiv1.GetSessionResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	agent := a.sessions[r.SessionId]
	if agent == nil {
		agent = &apiv1.ResourceReference{Namespace: "briquettes", Name: "foreman"}
	}
	return &apiv1.GetSessionResponse{Session: &apiv1.Session{Id: r.SessionId, Agent: &apiv1.AgentProvenance{Ref: agent}}}, nil
}

func (a *toolAgent) ListTasks(_ context.Context, r *a2a.ListTasksRequest) (*a2a.ListTasksResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	tasks := []*a2a.Task{}
	for _, task := range a.tasks[r.Tenant] {
		if task.ContextID == r.ContextID && (r.Status == "" || r.Status == task.Status.State) {
			copy := *task
			tasks = append(tasks, &copy)
		}
	}
	slices.SortFunc(tasks, func(a, b *a2a.Task) int { return strings.Compare(string(a.ID), string(b.ID)) })
	return &a2a.ListTasksResponse{Tasks: tasks}, nil
}
func (a *toolAgent) CancelTask(_ context.Context, r *a2a.CancelTaskRequest) (*a2a.Task, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	task := a.tasks[r.Tenant][r.ID]
	if task == nil {
		return nil, a2a.ErrTaskNotFound
	}
	copy := *task
	copy.Status.State = a2a.TaskStateCanceled
	a.tasks[r.Tenant][r.ID] = &copy
	return &copy, nil
}

func TestCancellationStopsForemanAndExpertTasks(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	agent := &toolAgent{}
	remote, err := kagent.NewConnections(agentGateway(t, agent))
	require.NoError(t, err)
	defer remote.Close()
	pool := poolWithRoster(t, testConfig())
	service := startService(t, pool, testConfig(), remote)
	created := createTestWorkItem(t, ctx, service, "Cancel me", "Stop all work")
	id, foremanSession := created.ID, created.Foreman.SessionID
	owner := testAgent(foremanSession, "foreman")
	for _, expertID := range []string{"spec", "review"} {
		sent, err := service.Experts.SendExpertMessage(actors.WithActor(ctx, owner), workitems.ID(id), delegations.MessageRequest{ExpertID: expertID, Message: "Work"})
		require.NoError(t, err)
		agent.waitForAcceptance(t, ctx, string(sent))
	}
	// The sweep includes a foreman task without a saved per-task reference.
	err = chatadapter.NewDelivery(remote.A2A()).SendForemanNotification(ctx, conversations.ForemanNotification{WorkItemID: id, SessionID: foremanSession, MessageID: "notice", Message: "Update"})
	require.NoError(t, err)
	require.NoError(t, service.CancelWorkItem(actors.WithActor(ctx, actors.Actor{ID: "cancel-user", Name: "user"}), workitems.ID(id)))
	require.Eventually(t, func() bool {
		agent.mu.Lock()
		defer agent.mu.Unlock()
		for _, tasks := range agent.tasks {
			for _, task := range tasks {
				if task.Status.State != a2a.TaskStateCanceled {
					return false
				}
			}
		}
		return true
	}, 5*time.Second, 10*time.Millisecond)
	item, err := service.GetWorkItem(ctx, workitems.ID(id))
	require.NoError(t, err)
	require.Equal(t, "canceled", item.Status)
	agent.mu.Lock()
	defer agent.mu.Unlock()
	count := 0
	for _, tasks := range agent.tasks {
		for _, task := range tasks {
			count++
			require.Equal(t, a2a.TaskStateCanceled, task.Status.State)
		}
	}
	require.Equal(t, 3, count)
}

func (a *toolAgent) ListSessions(_ context.Context, r *apiv1.ListSessionsRequest) (*apiv1.ListSessionsResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := &apiv1.ListSessionsResponse{}
	for id, agent := range a.sessions {
		if r.Agent == nil || agent.Namespace == r.Agent.Namespace && agent.Name == r.Agent.Name {
			out.Sessions = append(out.Sessions, &apiv1.Session{Id: id, Agent: &apiv1.AgentProvenance{Ref: agent}})
		}
	}
	slices.SortFunc(out.Sessions, func(a, b *apiv1.Session) int { return strings.Compare(a.Id, b.Id) })
	return out, nil
}

func createTestWorkItem(t *testing.T, ctx context.Context, service *testApp, title, description string) workitems.Detail {
	t.Helper()
	ctx = actors.WithActor(ctx, actors.Actor{ID: "creator", Name: "fixture"})
	item, err := service.createAndRead(ctx, workitems.CreateRequest{RequestID: workitems.RequestID(uuid.NewString()), Creation: workitems.Creation{Title: title, Description: description, Repository: "demo"}})
	require.NoError(t, err)
	return item
}
