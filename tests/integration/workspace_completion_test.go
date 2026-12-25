//go:build integration

package integration

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/agents"
	agentdb "github.com/ember-workbench/briquettes/internal/agents/postgres"
	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/conversations"
	chatadapter "github.com/ember-workbench/briquettes/internal/conversations/kagent"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

func TestWorkspaceCompletesWorkWithoutAForemanCompletionBinding(t *testing.T) {
	ctx := t.Context()
	cfg := testConfig()
	cfg.Teams["delivery"] = testTeam{Name: "Delivery", Foreman: "foreman"}
	pool := poolWithRoster(t, cfg)
	catalogue := agents.NewService(config.DefaultNamespace, agentdb.NewRepository(pool), postgres.NewTransactions(pool))
	require.NoError(t, catalogue.ApplyTemplate(ctx, "foreman", &agents.AgentTemplate{
		ID:          uuid.NewSHA1(uuid.NameSpaceURL, []byte("template/foreman")),
		Description: "Coordinate work.",
		MCP: []agents.MCPBinding{{
			Namespace: config.DefaultNamespace, GroupKind: "RemoteMCPServer", Name: "briquettes",
			Tools: []string{"br_get_work_item", "br_request_sandbox", "br_sandbox_write_file"},
		}},
	}))
	remote, err := kagent.NewConnections(agentGateway(t, &toolAgent{}))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, remote.Close()) })
	service := startService(t, pool, cfg, remote)
	chats := conversations.NewService(chatadapter.NewReader(remote.Sessions(), remote.A2A()), service)
	handler, err := serverHandler(service, chats, remote)
	require.NoError(t, err)
	host := httptest.NewServer(handler)
	t.Cleanup(host.Close)
	client, err := briquettesapi.NewClientWithResponses(host.URL)
	require.NoError(t, err)

	teamList, err := client.ListTeamsWithResponse(ctx, nil)
	require.NoError(t, err)
	require.NotNil(t, teamList.JSON200, string(teamList.Body))
	require.Len(t, teamList.JSON200.Teams, 1)
	require.Empty(t, teamList.JSON200.Teams[0].Feedback)

	item := createTestWorkItem(t, ctx, service, "Check eligibility", "Complete without the tool")
	ack, err := client.CompleteWorkItemWithResponse(ctx, item.ID, nil, briquettesapi.CompleteWorkItemJSONRequestBody{})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, ack.StatusCode(), string(ack.Body))
	result, err := client.GetWorkItemWithResponse(ctx, item.ID, nil)
	require.NoError(t, err)
	require.NotNil(t, result.JSON200, string(result.Body))
	require.EqualValues(t, "completed", result.JSON200.Status)
	require.Nil(t, result.JSON200.Summary)
}
