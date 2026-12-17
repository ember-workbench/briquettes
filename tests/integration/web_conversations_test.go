package integration

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/conversations"
	"github.com/ember-workbench/briquettes/internal/coordination"
	"github.com/ember-workbench/briquettes/internal/experts"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/mcpserver"
	"github.com/ember-workbench/briquettes/internal/server"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

func TestWebConversationUsesNativeA2AAndRecordedExpertLinks(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	agent := &toolAgent{}
	remote, err := kagent.New(agentGateway(t, agent))
	require.NoError(t, err)
	defer remote.Close()
	memory := newMemoryTemporal(t)
	memory.remote = remote
	cfg := testConfig()
	cfg.Foreman = config.AgentRef{Namespace: "briquettes", Name: "foreman"}
	service := &coordination.Service{Client: memory.client, Config: cfg, Remote: remote}
	chats := &conversations.Service{Provider: &kagent.ConversationProvider{Client: remote, Foreman: cfg.Foreman}, Items: service}
	handler, err := serverHandler(service, chats)
	require.NoError(t, err)
	app := httptest.NewServer(handler)
	defer app.Close()
	client, err := briquettesapi.NewClientWithResponses(app.URL)
	require.NoError(t, err)
	created, err := client.CreateConversationWithResponse(ctx, nil, briquettesapi.CreateConversationJSONRequestBody{RequestID: "web-session-1", Name: "Recovery"})
	require.NoError(t, err)
	require.NotNil(t, created.JSON201, string(created.Body))
	id := created.JSON201.ID
	listed, err := client.ListConversationsWithResponse(ctx, &briquettesapi.ListConversationsParams{})
	require.NoError(t, err)
	require.NotNil(t, listed.JSON200, string(listed.Body))
	require.Len(t, listed.JSON200.Items, 1)
	require.Equal(t, id, listed.JSON200.Items[0].ID)
	agentClient := a2aclient.NewJSONRPCTransport(app.URL+"/api/a2a", app.Client())
	message := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("Investigate recovery"))
	message.ID = "web-message-1"
	message.ContextID = id
	result, err := agentClient.SendMessage(ctx, a2aclient.ServiceParams{}, &a2a.SendMessageRequest{Message: message, Config: &a2a.SendMessageConfig{ReturnImmediately: true}})
	require.NoError(t, err)
	sent := result.(*a2a.Task)
	require.Equal(t, a2a.TaskStateWorking, sent.Status.State)
	read, err := client.GetConversationWithResponse(ctx, id, &briquettesapi.GetConversationParams{})
	require.NoError(t, err)
	require.NotNil(t, read.JSON200, string(read.Body))
	require.Equal(t, "Investigate recovery", read.JSON200.Tasks[0].Entries[0].Text)
	foreman, err := connectMCP(ctx, app.URL+"/mcp", id)
	require.NoError(t, err)
	defer foreman.Close()
	var work struct {
		WorkItemID string `json:"work_item_id"`
	}
	require.NoError(t, callTool(ctx, foreman, "br_create_work_item", map[string]any{"title": "Recovery", "description": "Restore interrupted work", "repository": "demo"}, &work))
	var request experts.MessageResponse
	require.NoError(t, callTool(ctx, foreman, "br_send_expert_message", map[string]any{"expert_id": "spec", "message": "Investigate recovery"}, &request))
	agent.waitForAcceptance(t, request.TaskID)
	item, err := service.GetWorkItem(ctx, work.WorkItemID)
	require.NoError(t, err)
	expertID := item.Experts["spec"].SessionID
	require.NotEmpty(t, expertID)
	expert, err := client.GetConversationWithResponse(ctx, expertID, &briquettesapi.GetConversationParams{})
	require.NoError(t, err)
	require.NotNil(t, expert.JSON200, string(expert.Body))
	require.Equal(t, "spec", expert.JSON200.Role)
	require.Equal(t, work.WorkItemID, *expert.JSON200.WorkItemID)
	// Read-only experts use the same binding with an optional context-routing hint.
	agent.mu.Lock()
	expertTaskID := agent.accepted[request.TaskID]
	agent.mu.Unlock()
	expertParams := a2aclient.ServiceParams{kagent.ContextRouteHeader: []string{expertID}}
	expertTask, err := agentClient.GetTask(ctx, expertParams, &a2a.GetTaskRequest{ID: expertTaskID})
	require.NoError(t, err)
	require.Equal(t, expertID, expertTask.ContextID)
	_, err = agentClient.CancelTask(ctx, expertParams, &a2a.CancelTaskRequest{ID: expertTaskID})
	require.ErrorIs(t, err, a2a.ErrUnauthorized)
	deniedMessage := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("Bypass foreman"))
	deniedMessage.ID = "bypass-1"
	deniedMessage.ContextID = expertID
	_, err = agentClient.SendMessage(ctx, a2aclient.ServiceParams{}, &a2a.SendMessageRequest{Message: deniedMessage, Config: &a2a.SendMessageConfig{ReturnImmediately: true}})
	require.ErrorIs(t, err, a2a.ErrUnauthorized)
	agent.mu.Lock()
	task := agent.tasks["briquettes/foreman"][a2a.TaskID(sent.ID)]
	task.Status.State = a2a.TaskStateInputRequired
	agent.mu.Unlock()
	continuation := sent.ID
	reply := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("Retry it"))
	reply.ID = "web-message-2"
	reply.ContextID = id
	reply.TaskID = continuation
	resumed, err := agentClient.SendMessage(ctx, a2aclient.ServiceParams{}, &a2a.SendMessageRequest{Message: reply, Config: &a2a.SendMessageConfig{ReturnImmediately: true}})
	require.NoError(t, err)
	require.Equal(t, continuation, resumed.(*a2a.Task).ID)
	canceled, err := client.CancelWorkItemWithResponse(ctx, work.WorkItemID, nil)
	require.NoError(t, err)
	require.Equal(t, 202, canceled.StatusCode())
	// Starting through A2A does not require the optional named-context helper.
	opening := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("Start a new context"))
	opening.ID = "direct-opening"
	direct, err := agentClient.SendMessage(ctx, a2aclient.ServiceParams{}, &a2a.SendMessageRequest{Message: opening, Config: &a2a.SendMessageConfig{ReturnImmediately: true}})
	require.NoError(t, err)
	directTask := direct.(*a2a.Task)
	require.NotEmpty(t, directTask.ContextID)
	directRead, err := agentClient.GetTask(ctx, a2aclient.ServiceParams{}, &a2a.GetTaskRequest{ID: directTask.ID})
	require.NoError(t, err)
	require.Equal(t, directTask.ID, directRead.ID)
	require.Equal(t, directTask.ContextID, directRead.ContextID)

}

func serverHandler(service *coordination.Service, chats *conversations.Service) (http.Handler, error) {
	provider := chats.Provider.(*kagent.ConversationProvider)
	return fixtureHTTP(service, mcpserver.New(service, nil, fixtureActor), server.Options{Agent: server.NewAgentHandler(&kagent.TaskGateway{Client: provider.Client, Foreman: provider.Foreman, Scope: chats}), Conversations: chats, Canceler: service})
}
