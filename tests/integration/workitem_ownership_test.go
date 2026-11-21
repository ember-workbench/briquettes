package integration

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/coordination"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/mcpserver"
	"github.com/ember-workbench/briquettes/internal/server"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

func TestForemenReadAndCompleteOnlyTheirOwnWorkItems(t *testing.T) {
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
	first, err := connectMCP(ctx, app.URL+"/mcp", foremanSession)
	require.NoError(t, err)
	defer first.Close()
	second, err := connectMCP(ctx, app.URL+"/mcp", "41924c9a-005f-46dc-a3a0-5b556bba721d")
	require.NoError(t, err)
	defer second.Close()
	var item workitems.WorkItem
	require.Error(t, callTool(ctx, first, "br_get_work_item", map[string]any{}, &item))
	require.Error(t, callTool(ctx, first, "br_complete_work_item", map[string]any{"summary": "Before creation"}, &item))
	var created struct {
		ID string `json:"work_item_id"`
	}
	require.NoError(t, callTool(ctx, first, "br_create_work_item", map[string]any{"title": "First", "description": "First goal", "repository": "demo"}, &created))
	firstID := created.ID
	require.NoError(t, callTool(ctx, second, "br_create_work_item", map[string]any{"title": "Second", "description": "Second goal", "repository": "demo"}, &created))
	secondID := created.ID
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
		Items []workitems.WorkItem `json:"items"`
	}
	require.NoError(t, callTool(ctx, first, "br_find_work_items", map[string]any{}, &collection))
	require.Len(t, collection.Items, 2)
	require.Error(t, callTool(ctx, first, "br_get_work_item", map[string]any{"work_item_id": secondID}, &item))
	require.Error(t, callTool(ctx, first, "br_complete_work_item", map[string]any{"work_item_id": secondID, "summary": "Close another item"}, &item))
	require.NoError(t, callTool(ctx, first, "br_complete_work_item", map[string]any{"summary": "First goal satisfied"}, &item))
	require.Equal(t, firstID, item.ID)
	require.Equal(t, "First", item.Title)
	require.Equal(t, "completed", item.Status)
	require.Equal(t, "First goal satisfied", item.Completion.Summary)
	require.Equal(t, foremanSession, item.Completion.Caller.SessionID)
	require.NoError(t, callTool(ctx, first, "br_get_work_item", map[string]any{}, &item))
	require.Equal(t, "completed", item.Status)
	require.NoError(t, callTool(ctx, first, "br_complete_work_item", map[string]any{"summary": "First goal satisfied"}, &item))
	require.Error(t, callTool(ctx, first, "br_complete_work_item", map[string]any{"summary": "Different summary"}, &item))
	item = workitems.WorkItem{}
	require.NoError(t, callTool(ctx, second, "br_get_work_item", map[string]any{}, &item))
	require.Equal(t, secondID, item.ID)
	require.Equal(t, "open", item.Status)
	require.Nil(t, item.Completion)
	// ID-based application reads remain available to the REST transport.
	item, err = service.GetWorkItem(ctx, secondID)
	require.NoError(t, err)
	require.Equal(t, secondID, item.ID)
}
