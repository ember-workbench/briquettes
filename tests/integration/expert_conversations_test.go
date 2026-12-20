//go:build integration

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
	"github.com/ember-workbench/briquettes/internal/delegations"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/mcpserver"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

func TestForemanAllExpertConversations(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	deployed := testConfig()
	rosterConfig := deployed.Teams["delivery"].Experts
	clear(rosterConfig)
	agent := &toolAgent{expertTenants: make(map[string]bool)}
	for _, id := range []string{"demo-implement", "demo-platform", "demo-security", "demo-spec"} {
		rosterConfig[id] = config.Expert{Description: "Consult " + id}
		agent.expertTenants["briquettes/"+id] = true
	}
	rosterConfig["demo-security"] = config.Expert{Description: "Assess security risks."}
	remote, err := kagent.NewConnections(agentGateway(t, agent))
	require.NoError(t, err)
	defer remote.Close()
	pool := poolWithRoster(t, deployed)
	service := startService(t, pool, deployed, remote)
	handler, err := fixtureHTTP(service, mcpserver.New(service.tools(), fixtureActor))
	require.NoError(t, err)
	app := httptest.NewServer(handler)
	defer app.Close()
	foreman, err := connectMCP(ctx, app.URL+"/mcp", foremanSession)
	require.NoError(t, err)
	defer foreman.Close()
	var roster struct {
		Experts []workitems.Expert `json:"experts"`
	}
	require.Error(t, callTool(ctx, foreman, "br_list_experts", nil, &roster))
	var sent messageResponse
	require.Error(t, callTool(ctx, foreman, "br_send_expert_message", map[string]any{"expert_id": "demo-spec", "message": "Before creation"}, &sent))
	created := createTestWorkItem(t, ctx, service, "All experts", "Conversation routing")
	foremanSession := created.Foreman.SessionID
	foreman, err = connectMCP(ctx, app.URL+"/mcp", foremanSession)
	require.NoError(t, err)
	defer foreman.Close()
	require.NoError(t, callTool(ctx, foreman, "br_list_experts", nil, &roster))
	var idsInRoster []string
	for _, expert := range roster.Experts {
		idsInRoster = append(idsInRoster, expert.ID)
		require.NotEmpty(t, expert.Description)
	}
	require.Equal(t, []string{"demo-implement", "demo-platform", "demo-security", "demo-spec"}, idsInRoster)
	require.Equal(t, "Assess security risks.", roster.Experts[2].Description)

	first := map[string]string{}
	var response delegations.Response
	waitForCompletedResponse := func(session *mcp.ClientSession, taskID, answer string) {
		t.Helper()
		// The fixture can finish before the worker records the provider task reference.
		require.EventuallyWithT(t, func(c *assert.CollectT) {
			var completed delegations.Response
			if assert.NoError(c, callTool(ctx, session, "br_get_expert_response", map[string]any{"delegation_id": taskID}, &completed)) {
				assert.Equal(c, "completed", completed.Status)
				assert.Equal(c, answer, completed.Response)
			}
		}, time.Second, time.Millisecond)
	}
	for _, id := range idsInRoster {
		require.NoError(t, callTool(ctx, foreman, "br_send_expert_message", map[string]any{"expert_id": id, "message": "First " + id}, &sent))
		first[id] = sent.DelegationID
		var item workitems.Detail
		require.NoError(t, callTool(ctx, foreman, "br_get_work_item", map[string]any{}, &item))
		require.Contains(t, item.Experts, id)
		tasks := item.Experts[id].Delegations
		require.Len(t, tasks, 1)
		require.Equal(t, first[id], tasks[0].DelegationID)
		require.NoError(t, callTool(ctx, foreman, "br_get_expert_response", map[string]any{"delegation_id": first[id]}, &response))
		require.Equal(t, "pending", response.Status)
		agent.finishFor(t, ctx, id, first[id], "First answer from "+id)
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
	otherCreated := createTestWorkItem(t, ctx, service, "Other", "Isolation")
	other, err := connectMCP(ctx, app.URL+"/mcp", otherCreated.Foreman.SessionID)
	require.NoError(t, err)
	defer other.Close()
	agent.mu.Lock()
	reads := agent.reads
	agent.mu.Unlock()
	for _, id := range idsInRoster {
		require.Error(t, callTool(ctx, other, "br_get_expert_response", map[string]any{"delegation_id": first[id]}, &response))
		require.Error(t, callTool(ctx, other, "br_send_expert_message", map[string]any{"expert_id": id, "delegation_id": first[id], "message": "Other item"}, &sent))
	}
	agent.mu.Lock()
	require.Equal(t, reads, agent.reads)
	agent.mu.Unlock()
	changed := testConfig()
	recovered := startService(t, pool, changed, remote)
	handler, err = fixtureHTTP(recovered, mcpserver.New(recovered.tools(), fixtureActor))
	require.NoError(t, err)
	restarted := httptest.NewServer(handler)
	defer restarted.Close()
	resumed, err := connectMCP(ctx, restarted.URL+"/mcp", foremanSession)
	require.NoError(t, err)
	defer resumed.Close()
	ids := map[string]string{}
	for _, id := range idsInRoster {
		require.NoError(t, callTool(ctx, resumed, "br_send_expert_message", map[string]any{"expert_id": id, "message": "Follow-up " + id}, &sent))
		ids[id] = sent.DelegationID
		agent.finishFor(t, ctx, id, sent.DelegationID, "Second answer from "+id)
		require.NoError(t, callTool(ctx, resumed, "br_get_expert_response", map[string]any{"delegation_id": first[id]}, &response))
		require.Equal(t, "First answer from "+id, response.Response)
	}
	item, err := recovered.GetWorkItem(ctx, workitems.ID(created.ID))
	require.NoError(t, err)
	sessions := map[string]bool{}
	for _, id := range idsInRoster {
		entry := item.Experts[id]
		require.Len(t, entry.Delegations, 2)
		require.NotEmpty(t, entry.SessionID)
		require.False(t, sessions[entry.SessionID])
		sessions[entry.SessionID] = true
	}
	agent.mu.Lock()
	require.Len(t, agent.requests, 2*len(idsInRoster))
	for i, id := range idsInRoster {
		request := agent.requests[i+len(idsInRoster)]
		require.Equal(t, "briquettes/"+id, request.Tenant)
		require.Equal(t, item.Experts[id].SessionID, request.Message.ContextID)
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
