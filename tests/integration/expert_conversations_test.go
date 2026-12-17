package integration

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/coordination"
	"github.com/ember-workbench/briquettes/internal/experts"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/mcpserver"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

func TestForemanAllExpertConversations(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	deployed := testConfig()
	agent := &toolAgent{expertTenants: make(map[string]bool)}
	for role, binding := range deployed.Experts {
		binding.Name = "demo-" + binding.Name
		deployed.Experts[role] = binding
		agent.expertTenants[binding.Namespace+"/"+binding.Name] = true
	}
	remote, err := kagent.New(agentGateway(t, agent))
	require.NoError(t, err)
	defer remote.Close()
	memory := newMemoryTemporal(t)
	memory.remote = remote
	service := &coordination.Service{Client: memory.client, Config: deployed, Remote: remote}
	handler, err := fixtureHTTP(service, mcpserver.New(service, nil, fixtureActor))
	require.NoError(t, err)
	app := httptest.NewServer(handler)
	defer app.Close()
	foreman, err := connectMCP(ctx, app.URL+"/mcp", foremanSession)
	require.NoError(t, err)
	defer foreman.Close()
	var roster struct {
		Experts []experts.Expert `json:"experts"`
	}
	require.NoError(t, callTool(ctx, foreman, "br_list_experts", nil, &roster))
	var idsInRoster []string
	for _, expert := range roster.Experts {
		idsInRoster = append(idsInRoster, expert.ID)
		require.NotEmpty(t, expert.Description)
	}
	require.Equal(t, []string{"demo-spec", "demo-implement", "demo-review", "demo-platform"}, idsInRoster)
	roles := []string{"spec", "implement", "review", "platform"}
	var sent experts.MessageResponse
	for _, id := range idsInRoster {
		require.Error(t, callTool(ctx, foreman, "br_send_expert_message", map[string]any{"expert_id": id, "message": "Before creation"}, &sent))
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
	waitForCompletedResponse := func(session *mcp.ClientSession, taskID, answer string) {
		t.Helper()
		// The fixture can finish before the workflow records the provider task reference.
		require.EventuallyWithT(t, func(c *assert.CollectT) {
			var completed experts.Response
			if assert.NoError(c, callTool(ctx, session, "br_get_expert_response", map[string]any{"task_id": taskID}, &completed)) {
				assert.Equal(c, "completed", completed.Status)
				assert.Equal(c, answer, completed.Response)
			}
		}, time.Second, time.Millisecond)
	}
	for i, id := range idsInRoster {
		require.NoError(t, callTool(ctx, foreman, "br_send_expert_message", map[string]any{"expert_id": id, "message": "First " + id}, &sent))
		first[id] = sent.TaskID
		var item workitems.WorkItem
		require.NoError(t, callTool(ctx, foreman, "br_get_work_item", map[string]any{}, &item))
		require.NotContains(t, item.Experts, id)
		tasks := item.Experts[roles[i]].Tasks
		require.Len(t, tasks, 1)
		require.Equal(t, first[id], tasks[0].TaskID)
		require.NoError(t, callTool(ctx, foreman, "br_get_expert_response", map[string]any{"task_id": first[id]}, &response))
		require.Equal(t, "pending", response.Status)
		agent.finishFor(t, id, first[id], "First answer from "+id)
		waitForCompletedResponse(foreman, first[id], "First answer from "+id)
	}
	// Reuse native IDs across agents to verify routing also includes the expert target.
	agent.mu.Lock()
	for i, id := range idsInRoster {
		require.Equal(t, "briquettes/"+id, agent.requests[i].Tenant)
		require.Equal(t, a2a.TaskID("task-1"), agent.accepted[first[id]])
		require.NotEqual(t, "task-1", first[id])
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
	for _, id := range idsInRoster {
		require.Error(t, callTool(ctx, other, "br_get_expert_response", map[string]any{"task_id": first[id]}, &response))
		require.Error(t, callTool(ctx, other, "br_send_expert_message", map[string]any{"expert_id": id, "task_id": first[id], "message": "Other item"}, &sent))
	}
	agent.mu.Lock()
	require.Equal(t, reads, agent.reads)
	agent.mu.Unlock()
	changed := testConfig()
	for role := range changed.Experts {
		changed.Experts[role] = config.AgentRef{Namespace: "different", Name: "changed-" + string(role)}
	}
	recovered := &coordination.Service{Client: memory.client, Config: changed, Remote: remote}
	handler, err = fixtureHTTP(recovered, mcpserver.New(recovered, nil, fixtureActor))
	require.NoError(t, err)
	restarted := httptest.NewServer(handler)
	defer restarted.Close()
	resumed, err := connectMCP(ctx, restarted.URL+"/mcp", foremanSession)
	require.NoError(t, err)
	defer resumed.Close()
	ids := map[string]string{}
	for _, id := range idsInRoster {
		require.NoError(t, callTool(ctx, resumed, "br_send_expert_message", map[string]any{"expert_id": id, "message": "Follow-up " + id}, &sent))
		ids[id] = sent.TaskID
		agent.finishFor(t, id, sent.TaskID, "Second answer from "+id)
		require.NoError(t, callTool(ctx, resumed, "br_get_expert_response", map[string]any{"task_id": first[id]}, &response))
		require.Equal(t, "First answer from "+id, response.Response)
	}
	item, err := recovered.GetWorkItem(ctx, created.ID)
	require.NoError(t, err)
	sessions := map[string]bool{}
	for _, role := range roles {
		entry := item.Experts[role]
		require.Len(t, entry.Tasks, 2)
		require.NotEmpty(t, entry.SessionID)
		require.False(t, sessions[entry.SessionID])
		sessions[entry.SessionID] = true
		require.Equal(t, foremanSession, entry.Tasks[1].Caller.SessionID)
	}
	agent.mu.Lock()
	require.Len(t, agent.requests, 2*len(idsInRoster))
	for i, id := range idsInRoster {
		request := agent.requests[i+len(idsInRoster)]
		require.Equal(t, "briquettes/"+id, request.Tenant)
		require.Equal(t, item.Experts[roles[i]].SessionID, request.Message.ContextID)
		require.Equal(t, "Follow-up "+id, request.Message.Parts[0].Text())
	}
	agent.mu.Unlock()
	require.NoError(t, callTool(ctx, resumed, "br_complete_work_item", map[string]any{"summary": "Communication verified"}, &item))
	for _, id := range idsInRoster {
		require.Error(t, callTool(ctx, resumed, "br_send_expert_message", map[string]any{"expert_id": id, "message": "Too late"}, &sent))
		waitForCompletedResponse(resumed, ids[id], "Second answer from "+id)
	}
	agent.mu.Lock()
	require.Len(t, agent.requests, 2*len(idsInRoster))
	agent.mu.Unlock()
}
