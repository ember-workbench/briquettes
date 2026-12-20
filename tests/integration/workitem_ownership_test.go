//go:build integration

package integration

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/mcpserver"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

func TestForemenReadAndCompleteOnlyTheirOwnWorkItems(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	agent := &toolAgent{}
	remote, err := kagent.NewConnections(agentGateway(t, agent))
	require.NoError(t, err)
	defer remote.Close()
	pool := poolWithRoster(t, testConfig())
	service := startService(t, pool, testConfig(), remote)
	handler, err := fixtureHTTP(service, mcpserver.New(service.tools(), fixtureActor))
	require.NoError(t, err)
	app := httptest.NewServer(handler)
	defer app.Close()
	first, err := connectMCP(ctx, app.URL+"/mcp", foremanSession)
	require.NoError(t, err)
	defer first.Close()
	second, err := connectMCP(ctx, app.URL+"/mcp", "41924c9a-005f-46dc-a3a0-5b556bba721d")
	require.NoError(t, err)
	defer second.Close()
	var item workitems.Detail
	require.Error(t, callTool(ctx, first, "br_get_work_item", map[string]any{}, &item))
	require.Error(t, callTool(ctx, first, "br_complete_work_item", map[string]any{"summary": "Before creation"}, &item))
	firstItem := createTestWorkItem(t, ctx, service, "First", "First goal")
	firstID, foremanSession := firstItem.ID, firstItem.Foreman.SessionID
	first, err = connectMCP(ctx, app.URL+"/mcp", foremanSession)
	require.NoError(t, err)
	defer first.Close()
	secondItem := createTestWorkItem(t, ctx, service, "Second", "Second goal")
	secondID := secondItem.ID
	second, err = connectMCP(ctx, app.URL+"/mcp", secondItem.Foreman.SessionID)
	require.NoError(t, err)
	defer second.Close()
	require.NotEqual(t, firstID, secondID)
	require.NoError(t, callTool(ctx, first, "br_get_work_item", map[string]any{}, &item))
	require.Equal(t, firstID, item.ID)
	require.Equal(t, "First", item.Title)
	require.Equal(t, foremanSession, item.Foreman.SessionID)
	require.Equal(t, "demo", item.Repository.Name)
	require.NoError(t, callTool(ctx, second, "br_get_work_item", map[string]any{}, &item))
	require.Equal(t, secondID, item.ID)
	require.Equal(t, "Second", item.Title)
	var collection struct {
		Items []workitems.Detail `json:"items"`
	}
	require.NoError(t, callTool(ctx, first, "br_find_work_items", map[string]any{}, &collection))
	require.Len(t, collection.Items, 2)
	require.Error(t, callTool(ctx, first, "br_get_work_item", map[string]any{"work_item_id": secondID}, &item))
	require.Error(t, callTool(ctx, first, "br_complete_work_item", map[string]any{"work_item_id": secondID, "summary": "Close another item"}, &item))
	require.NoError(t, callTool(ctx, first, "br_complete_work_item", map[string]any{"summary": "First goal satisfied"}, &item))
	require.Equal(t, firstID, item.ID)
	require.Equal(t, "First", item.Title)
	require.Equal(t, "completed", item.Status)
	require.Equal(t, "First goal satisfied", item.Summary)
	require.NoError(t, callTool(ctx, first, "br_get_work_item", map[string]any{}, &item))
	require.Equal(t, "completed", item.Status)
	require.NoError(t, callTool(ctx, first, "br_complete_work_item", map[string]any{"summary": "First goal satisfied"}, &item))
	require.Error(t, callTool(ctx, first, "br_complete_work_item", map[string]any{"summary": "Different summary"}, &item))
	item = workitems.Detail{}
	require.NoError(t, callTool(ctx, second, "br_get_work_item", map[string]any{}, &item))
	require.Equal(t, secondID, item.ID)
	require.Equal(t, "open", item.Status)
	require.Empty(t, item.Summary)
	// ID-based application reads remain available to the REST transport.
	item, err = service.GetWorkItem(ctx, workitems.ID(secondID))
	require.NoError(t, err)
	require.Equal(t, secondID, item.ID)
}
