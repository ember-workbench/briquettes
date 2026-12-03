package integration

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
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
	created, err := client.CreateConversationWithResponse(ctx, briquettesapi.CreateConversationJSONRequestBody{RequestID: "web-session-1", Name: "Recovery"})
	require.NoError(t, err)
	require.NotNil(t, created.JSON201, string(created.Body))
	id := created.JSON201.ID
	listed, err := client.ListConversationsWithResponse(ctx, &briquettesapi.ListConversationsParams{})
	require.NoError(t, err)
	require.NotNil(t, listed.JSON200, string(listed.Body))
	require.Len(t, listed.JSON200.Items, 1)
	require.Equal(t, id, listed.JSON200.Items[0].ID)
	sent, err := client.SendConversationMessageWithResponse(ctx, id, &briquettesapi.SendConversationMessageParams{}, briquettesapi.SendConversationMessageJSONRequestBody{RequestID: "web-message-1", Text: "Investigate recovery"})
	require.NoError(t, err)
	require.NotNil(t, sent.JSON202, string(sent.Body))
	require.Equal(t, "working", string(sent.JSON202.Status))
	read, err := client.GetConversationWithResponse(ctx, id, &briquettesapi.GetConversationParams{})
	require.NoError(t, err)
	require.NotNil(t, read.JSON200, string(read.Body))
	require.Equal(t, "Investigate recovery", read.JSON200.Messages[0].Entries[0].Text)
	foreman, err := connectMCP(ctx, app.URL+"/mcp", id)
	require.NoError(t, err)
	defer foreman.Close()
	var work struct {
		WorkItemID string `json:"work_item_id"`
	}
	require.NoError(t, callTool(ctx, foreman, "br_create_work_item", map[string]any{"title": "Recovery", "description": "Restore interrupted work", "repository": "demo"}, &work))
	var request experts.MessageResponse
	require.NoError(t, callTool(ctx, foreman, "br_send_spec_message", map[string]any{"message": "Investigate recovery"}, &request))
	agent.waitForAcceptance(t, request.RequestID)
	item, err := service.GetWorkItem(ctx, work.WorkItemID)
	require.NoError(t, err)
	expertID := item.Experts["spec"].SessionID
	require.NotEmpty(t, expertID)
	expert, err := client.GetConversationWithResponse(ctx, expertID, &briquettesapi.GetConversationParams{})
	require.NoError(t, err)
	require.NotNil(t, expert.JSON200, string(expert.Body))
	require.Equal(t, "spec", expert.JSON200.Role)
	require.Equal(t, work.WorkItemID, *expert.JSON200.WorkItemID)
	denied, err := client.SendConversationMessageWithResponse(ctx, expertID, &briquettesapi.SendConversationMessageParams{}, briquettesapi.SendConversationMessageJSONRequestBody{RequestID: "bypass-1", Text: "Bypass foreman"})
	require.NoError(t, err)
	require.Equal(t, 400, denied.StatusCode())
	agent.mu.Lock()
	task := agent.tasks["briquettes/foreman"][a2a.TaskID(sent.JSON202.ID)]
	task.Status.State = a2a.TaskStateInputRequired
	agent.mu.Unlock()
	continuation := sent.JSON202.ID
	resumed, err := client.SendConversationMessageWithResponse(ctx, id, &briquettesapi.SendConversationMessageParams{}, briquettesapi.SendConversationMessageJSONRequestBody{RequestID: "web-message-2", Text: "Retry it"})
	require.NoError(t, err)
	require.NotNil(t, resumed.JSON202, string(resumed.Body))
	require.Equal(t, continuation, resumed.JSON202.ID)
	canceled, err := client.CancelWorkItemWithResponse(ctx, work.WorkItemID)
	require.NoError(t, err)
	require.Equal(t, 202, canceled.StatusCode())
}

func serverHandler(service *coordination.Service, chats *conversations.Service) (http.Handler, error) {
	return server.New(service, mcpserver.New(service, nil), server.Options{Conversations: chats, Canceler: service})
}
