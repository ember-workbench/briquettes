//go:build integration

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

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/conversations"
	chatadapter "github.com/ember-workbench/briquettes/internal/conversations/kagent"
	"github.com/ember-workbench/briquettes/internal/delegations"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/mcpserver"
	"github.com/ember-workbench/briquettes/internal/server"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

func TestWebConversationUsesNativeA2AAndRecordedExpertLinks(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	agent := &toolAgent{}
	remote, err := kagent.NewConnections(agentGateway(t, agent))
	require.NoError(t, err)
	defer remote.Close()
	cfg := testConfig()

	pool := poolWithRoster(t, cfg)
	service := startService(t, pool, cfg, remote)
	chats := conversations.NewService(chatadapter.NewReader(remote.Sessions(), remote.A2A()), service)
	handler, err := serverHandler(service, chats, remote)
	require.NoError(t, err)
	app := httptest.NewServer(handler)
	defer app.Close()
	client, err := briquettesapi.NewClientWithResponses(app.URL)
	require.NoError(t, err)
	work := createTestWorkItem(t, ctx, service, "Recovery", "Restore interrupted work")
	id := work.Foreman.SessionID
	agentClient := a2aclient.NewJSONRPCTransport(app.URL+"/api/a2a", app.Client())
	message := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("Investigate recovery"))
	message.ID = "web-message-1"
	message.ContextID = id
	result, err := agentClient.SendMessage(ctx, a2aclient.ServiceParams{}, &a2a.SendMessageRequest{Message: message, Config: &a2a.SendMessageConfig{ReturnImmediately: true}})
	require.NoError(t, err)
	sent := result.(*a2a.Task)
	require.Equal(t, a2a.TaskStateWorking, sent.Status.State)
	foreman, err := connectMCP(ctx, app.URL+"/mcp", id)
	require.NoError(t, err)
	defer foreman.Close()
	read, err := client.GetWorkItemConversationWithResponse(ctx, work.ID, id, nil)
	require.NoError(t, err)
	require.NotNil(t, read.JSON200, string(read.Body))
	require.Equal(t, "Investigate recovery", read.JSON200.Tasks[0].Entries[0].Text)
	var request messageResponse
	require.NoError(t, callTool(ctx, foreman, "br_send_expert_message", map[string]any{"expert_id": "spec", "message": "Investigate recovery"}, &request))
	agent.waitForAcceptance(t, ctx, request.DelegationID)
	item, err := service.GetWorkItem(ctx, workitems.ID(work.ID))
	require.NoError(t, err)
	expertID := item.Experts["spec"].SessionID
	require.NotEmpty(t, expertID)
	// The work item now records both the Foreman and expert conversations.
	scoped, err := client.ListWorkItemConversationsWithResponse(ctx, work.ID, nil)
	require.NoError(t, err)
	require.NotNil(t, scoped.JSON200, string(scoped.Body))
	require.Len(t, scoped.JSON200.Items, 2)
	var contextIDs []string
	for _, c := range scoped.JSON200.Items {
		contextIDs = append(contextIDs, c.ID)
	}
	require.Equal(t, []string{id, expertID}, contextIDs)
	expert, err := client.GetWorkItemConversationWithResponse(ctx, work.ID, expertID, nil)
	require.NoError(t, err)
	require.NotNil(t, expert.JSON200, string(expert.Body))
	require.Equal(t, "spec", expert.JSON200.ExpertID)
	require.False(t, expert.JSON200.IsForeman)
	require.Equal(t, work.ID, *expert.JSON200.WorkItemID)
	// Read-only experts use the same binding with an optional context-routing hint.
	agent.mu.Lock()
	expertTaskID := agent.accepted[request.DelegationID]
	agent.mu.Unlock()
	expertParams := a2aclient.ServiceParams{chatadapter.ContextRouteHeader: []string{expertID}}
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
	canceled, err := client.CancelWorkItemWithResponse(ctx, work.ID, nil, briquettesapi.CancelWorkItemJSONRequestBody{})
	require.NoError(t, err)
	require.Equal(t, 202, canceled.StatusCode())
	// Starting through A2A does not require the optional named-context helper.
	opening := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("Start a new context"))
	opening.ID = "direct-opening"
	_, err = agentClient.SendMessage(ctx, a2aclient.ServiceParams{}, &a2a.SendMessageRequest{Message: opening, Config: &a2a.SendMessageConfig{ReturnImmediately: true}})
	require.ErrorIs(t, err, a2a.ErrInvalidParams)

}

func serverHandler(service *testApp, chats *conversations.Service, remote *kagent.Connections) (http.Handler, error) {
	return fixtureHTTP(service, mcpserver.New(service.tools(), fixtureActor), server.Options{Agent: server.NewAgentHandler(chatadapter.NewTaskGateway(remote.A2A(), chats)), Conversations: chats})
}

func TestRepositoryWorkItemBindsItsForemanBeforeFirstMessage(t *testing.T) {
	agent := &toolAgent{expertTenants: map[string]bool{"briquettes/platform-foreman": true}}
	remote, err := kagent.NewConnections(agentGateway(t, agent))
	require.NoError(t, err)
	defer remote.Close()
	cfg := testConfig()
	binding := config.AgentRef{Name: "platform-foreman"}
	cfg.Teams["platform"] = testTeam{Name: "Platform", Foreman: binding.Name}
	cfg.Repositories["infra"] = testRepository{URL: "https://github.com/example/infra.git", Team: "platform"}
	pool := poolWithRoster(t, cfg)
	service := startService(t, pool, cfg, remote)
	chats := conversations.NewService(chatadapter.NewReader(remote.Sessions(), remote.A2A()), service)
	h, err := serverHandler(service, chats, remote)
	require.NoError(t, err)
	app := httptest.NewServer(h)
	t.Cleanup(app.Close)
	client, err := briquettesapi.NewClientWithResponses(app.URL)
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	input := briquettesapi.CreateWorkItemJSONRequestBody{
		RequestID: "work-request", Repository: "infra", Title: "Review latency", Description: "Investigate the spike",
	}
	type result struct {
		response *briquettesapi.CreateWorkItemResponse
		err      error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			response, err := client.CreateWorkItemWithResponse(ctx, nil, input)
			results <- result{response, err}
		}()
	}
	first, retry := <-results, <-results
	require.NoError(t, first.err)
	require.NoError(t, retry.err)
	require.NotNil(t, first.response.JSON201, string(first.response.Body))
	require.NotNil(t, retry.response.JSON201, string(retry.response.Body))
	item := first.response.JSON201
	require.Equal(t, item, retry.response.JSON201)
	require.Equal(t, "/api/work-items/"+item.ID, first.response.HTTPResponse.Header.Get("Location"))
	require.Equal(t, "platform-foreman", item.Foreman.ExpertID)
	require.NotNil(t, item.Foreman.SessionID)
	session := *item.Foreman.SessionID
	require.NotEqual(t, item.ID, session)
	require.Equal(t, "infra", item.Repository.Name)
	require.NotEmpty(t, *item.Team)

	turn := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart(input.Description))
	turn.ID, turn.ContextID = "first-message", session
	agentClient := a2aclient.NewJSONRPCTransport(app.URL+"/api/a2a", app.Client())
	sent, err := agentClient.SendMessage(ctx, a2aclient.ServiceParams{}, &a2a.SendMessageRequest{
		Message: turn, Config: &a2a.SendMessageConfig{ReturnImmediately: true},
	})
	require.NoError(t, err)
	require.Equal(t, session, sent.(*a2a.Task).ContextID)
	agent.mu.Lock()
	require.Equal(t, "briquettes/platform-foreman", agent.requests[0].Tenant)
	agent.mu.Unlock()

	read, err := client.GetWorkItemConversationWithResponse(ctx, item.ID, session, nil)
	require.NoError(t, err)
	require.NotNil(t, read.JSON200, string(read.Body))
	require.True(t, read.JSON200.IsForeman)
	require.Equal(t, "platform-foreman", read.JSON200.ExpertID)
	require.Equal(t, input.Description, read.JSON200.Tasks[0].Entries[0].Text)
	roster, err := service.ListExperts(actors.WithActor(ctx, testAgent(session, binding.Name)), workitems.ID(item.ID))
	require.NoError(t, err)
	require.Empty(t, roster)
	_, err = service.ListExperts(actors.WithActor(ctx, testAgent("unlinked", binding.Name)), workitems.ID(item.ID))
	require.ErrorIs(t, err, apperr.ErrInvalid)
	input.Title = "Conflict"
	conflict, err := client.CreateWorkItemWithResponse(ctx, nil, input)
	require.NoError(t, err)
	require.Equal(t, http.StatusConflict, conflict.StatusCode())
}

func TestForemanConversationRemainsWritableAfterClosure(t *testing.T) {
	for _, status := range []string{"completed", "canceled"} {
		t.Run(status, func(t *testing.T) {
			ctx := t.Context()
			remote, err := kagent.NewConnections(agentGateway(t, &toolAgent{}))
			require.NoError(t, err)
			defer remote.Close()
			service, _ := newService(t, poolWithRoster(t, testConfig()), testConfig(), testAdapters(remote))
			item := createTestWorkItem(t, ctx, service, "Follow up", "Explain the result")
			owner := actors.WithActor(ctx, testAgent(item.Foreman.SessionID, item.Foreman.ExpertID))
			id := workitems.ID(item.ID)
			if status == "completed" {
				require.NoError(t, service.CompleteWorkItem(owner, id, workitems.CompleteRequest{Summary: "Done"}))
			} else {
				user := actors.WithActor(ctx, actors.Actor{ID: "user", Name: "User"})
				require.NoError(t, service.CancelWorkItem(user, id, ""))
			}
			_, err = service.Experts.SendExpertMessage(owner, id, delegations.MessageRequest{ExpertID: "spec", Message: "New work"})
			require.ErrorIs(t, err, apperr.ErrInvalid)
			chats := conversations.NewService(chatadapter.NewReader(remote.Sessions(), remote.A2A()), service.Queries)
			handler, err := serverHandler(service, chats, remote)
			require.NoError(t, err)
			app := httptest.NewServer(handler)
			defer app.Close()
			agent := a2aclient.NewJSONRPCTransport(app.URL+"/api/a2a", app.Client())
			followup := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("What happened?"))
			followup.ID, followup.ContextID = "follow-up", item.Foreman.SessionID
			sent, err := agent.SendMessage(ctx, a2aclient.ServiceParams{}, &a2a.SendMessageRequest{Message: followup, Config: &a2a.SendMessageConfig{ReturnImmediately: true}})
			require.NoError(t, err)
			require.Equal(t, item.Foreman.SessionID, sent.(*a2a.Task).ContextID)
			retained, err := service.GetWorkItem(ctx, id)
			require.NoError(t, err)
			require.Equal(t, status, retained.Status)
		})
	}
}
