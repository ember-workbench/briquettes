package integration

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/coordination"
	"github.com/ember-workbench/briquettes/internal/experts"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/mcpserver"
	"github.com/ember-workbench/briquettes/internal/server"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

func TestForemanAllExpertConversations(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	agent := &toolAgent{}
	remote, err := kagent.New(agentGateway(t, agent))
	require.NoError(t, err)
	defer remote.Close()
	memory := newMemoryTemporal(t)
	memory.remote = remote
	service := &coordination.Service{Client: memory.client, Config: testConfig(), Remote: remote}
	handler, err := server.New(service, mcpserver.New(service, nil))
	require.NoError(t, err)
	app := httptest.NewServer(handler)
	defer app.Close()
	foreman, err := connectMCP(ctx, app.URL+"/mcp", foremanSession)
	require.NoError(t, err)
	defer foreman.Close()
	pairs := []struct{ role, send, read string }{
		{"spec", "br_send_spec_message", "br_get_spec_response"},
		{"implement", "br_send_implement_message", "br_get_implement_response"},
		{"review", "br_send_review_message", "br_get_review_response"},
		{"platform", "br_send_platform_message", "br_get_platform_response"},
	}
	var sent experts.MessageResponse
	for _, p := range pairs {
		require.Error(t, callTool(ctx, foreman, p.send, map[string]any{"message": "Before creation"}, &sent))
	}
	agent.mu.Lock()
	require.Empty(t, agent.requests)
	agent.mu.Unlock()
	var created struct {
		ID string `json:"work_item_id"`
	}
	require.NoError(t, callTool(ctx, foreman, "br_create_work_item", map[string]any{"title": "All experts", "description": "Conversation routing", "repository": "demo"}, &created))
	first := map[string]string{}
	var response experts.Response
	// A spec-only handle cannot be read through any other expert tool.
	require.NoError(t, callTool(ctx, foreman, pairs[0].send, map[string]any{"message": "First spec"}, &sent))
	first["spec"] = sent.RequestID
	for _, p := range pairs[1:] {
		require.Error(t, callTool(ctx, foreman, p.read, map[string]any{"request_id": sent.RequestID}, &response))
	}
	agent.mu.Lock()
	require.Zero(t, agent.reads)
	agent.mu.Unlock()
	for _, p := range pairs {
		if p.role != "spec" {
			require.NoError(t, callTool(ctx, foreman, p.send, map[string]any{"message": "First " + p.role}, &sent))
			first[p.role] = sent.RequestID
		}
		var item workitems.WorkItem
		require.NoError(t, callTool(ctx, foreman, "br_get_work_item", map[string]any{}, &item))
		require.Equal(t, first[p.role], item.Experts[p.role].Requests[0].RequestID)
		require.NoError(t, callTool(ctx, foreman, p.read, map[string]any{"request_id": first[p.role]}, &response))
		require.Equal(t, "pending", response.Status)
		agent.finishFor(t, p.role, first[p.role], "First answer from "+p.role)
		require.NoError(t, callTool(ctx, foreman, p.read, map[string]any{"request_id": first[p.role]}, &response))
		require.Equal(t, "completed", response.Status)
		require.Equal(t, "First answer from "+p.role, response.Response)
	}
	// Reuse native IDs across agents to verify routing also includes the expert target.
	agent.mu.Lock()
	for _, p := range pairs {
		require.Equal(t, a2a.TaskID("task-1"), agent.accepted[first[p.role]])
		require.NotEqual(t, "task-1", first[p.role])
	}
	agent.mu.Unlock()
	other, err := connectMCP(ctx, app.URL+"/mcp", "41924c9a-005f-46dc-a3a0-5b556bba721d")
	require.NoError(t, err)
	defer other.Close()
	otherCreated := created
	require.NoError(t, callTool(ctx, other, "br_create_work_item", map[string]any{"title": "Other", "description": "Isolation", "repository": "demo"}, &otherCreated))
	agent.mu.Lock()
	reads := agent.reads
	agent.mu.Unlock()
	for _, p := range pairs {
		require.Error(t, callTool(ctx, other, p.read, map[string]any{"request_id": first[p.role]}, &response))
	}
	agent.mu.Lock()
	require.Equal(t, reads, agent.reads)
	agent.mu.Unlock()
	changed := testConfig()
	for role := range changed.Experts {
		changed.Experts[role] = config.AgentRef{Namespace: "different", Name: "changed-" + string(role)}
	}
	recovered := &coordination.Service{Client: memory.client, Config: changed, Remote: remote}
	handler, err = server.New(recovered, mcpserver.New(recovered, nil))
	require.NoError(t, err)
	restarted := httptest.NewServer(handler)
	defer restarted.Close()
	resumed, err := connectMCP(ctx, restarted.URL+"/mcp", foremanSession)
	require.NoError(t, err)
	defer resumed.Close()
	ids := map[string]string{}
	for _, p := range pairs {
		require.NoError(t, callTool(ctx, resumed, p.send, map[string]any{"message": "Follow-up " + p.role}, &sent))
		ids[p.role] = sent.RequestID
		agent.finishFor(t, p.role, sent.RequestID, "Second answer from "+p.role)
		require.NoError(t, callTool(ctx, resumed, p.read, map[string]any{"request_id": first[p.role]}, &response))
		require.Equal(t, "First answer from "+p.role, response.Response)
	}
	item, err := recovered.GetWorkItem(ctx, created.ID)
	require.NoError(t, err)
	sessions := map[string]bool{}
	for _, p := range pairs {
		entry := item.Experts[p.role]
		require.Len(t, entry.Requests, 2)
		require.NotEmpty(t, entry.SessionID)
		require.False(t, sessions[entry.SessionID])
		sessions[entry.SessionID] = true
		require.Equal(t, foremanSession, entry.Requests[1].Caller.SessionID)
	}
	agent.mu.Lock()
	require.Len(t, agent.requests, 2*len(pairs))
	for i, p := range pairs {
		request := agent.requests[i+len(pairs)]
		require.Equal(t, "briquettes/"+p.role, request.Tenant)
		require.Equal(t, item.Experts[p.role].SessionID, request.Message.ContextID)
		require.Equal(t, "Follow-up "+p.role, request.Message.Parts[0].Text())
	}
	agent.mu.Unlock()
	require.NoError(t, callTool(ctx, resumed, "br_complete_work_item", map[string]any{"summary": "Communication verified"}, &item))
	for _, p := range pairs {
		require.Error(t, callTool(ctx, resumed, p.send, map[string]any{"message": "Too late"}, &sent))
		require.NoError(t, callTool(ctx, resumed, p.read, map[string]any{"request_id": ids[p.role]}, &response))
		require.Equal(t, "Second answer from "+p.role, response.Response)
	}
	agent.mu.Lock()
	require.Len(t, agent.requests, 2*len(pairs))
	agent.mu.Unlock()
}
