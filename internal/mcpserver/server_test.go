package mcpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/triage"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

type fakeService struct {
	item   workitems.WorkItem
	calls  int
	caller workitems.Attribution
	err    error
}

func (s *fakeService) SendTriageMessage(_ context.Context, _ triage.MessageRequest, a workitems.Attribution) (triage.MessageResponse, error) {
	s.calls++
	s.caller = a
	return triage.MessageResponse{ResponseID: "response-1"}, s.err
}
func (s *fakeService) GetTriageResponse(_ context.Context, _ triage.ResponseRequest, a workitems.Attribution) (triage.Response, error) {
	s.calls++
	s.caller = a
	return triage.Response{Status: "completed", Response: "An ordinary answer"}, s.err
}
func (s *fakeService) FindWorkItems(context.Context) ([]workitems.WorkItem, error) {
	s.calls++
	return []workitems.WorkItem{}, s.err
}
func (s *fakeService) GetWorkItem(context.Context, string) (workitems.WorkItem, error) {
	s.calls++
	return s.item, s.err
}

func (s *fakeService) CreateWorkItem(_ context.Context, _ workitems.CreateRequest, a workitems.Attribution) (string, error) {
	s.calls++
	s.caller = a
	return "item-1", s.err
}
func (s *fakeService) CompleteWorkItem(_ context.Context, _ workitems.CompleteRequest, a workitems.Attribution) (workitems.WorkItem, error) {
	s.calls++
	s.caller = a
	return workitems.WorkItem{}, s.err
}

type headersTransport struct{ header string }

func (h headersTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", h.header)
	return http.DefaultTransport.RoundTrip(r)
}

func session(t *testing.T, s *fakeService, header string) (context.Context, *mcp.ClientSession) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	server := httptest.NewServer(New(s))
	t.Cleanup(server.Close)
	c := mcp.NewClient(&mcp.Implementation{Name: "wire-test", Version: "1"}, nil)
	connection, err := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: server.URL, HTTPClient: &http.Client{Transport: headersTransport{header}}}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = connection.Close() })
	return ctx, connection
}

func TestMCPMessageToolsAndStrictSchemas(t *testing.T) {
	s := &fakeService{}
	ctx, c := session(t, s, token(`{"actor.ate.dev":{"atespace":"team","actorName":"session-8ea51fb9-ef91-44f3-b27e-617266c69a5d","actorUID":"uid"}}`))
	list, err := c.ListTools(ctx, nil)
	require.NoError(t, err)
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
		require.NotNil(t, tool.OutputSchema)
		b, err := json.Marshal(tool.InputSchema)
		require.NoError(t, err)
		require.Contains(t, string(b), `"additionalProperties":false`)
	}
	sort.Strings(names)
	require.Equal(t, []string{"complete_work_item", "create_work_item", "find_work_items", "get_triage_response", "get_work_item", "send_triage_message"}, names)
	result, err := c.CallTool(ctx, &mcp.CallToolParams{Name: "send_triage_message", Arguments: map[string]any{"message": "Question"}})
	require.NoError(t, err)
	require.False(t, result.IsError)
	require.Equal(t, 1, s.calls)
	require.Equal(t, "uid", s.caller.ActorID)
	require.Equal(t, "session-8ea51fb9-ef91-44f3-b27e-617266c69a5d", s.caller.ActorName)
	response, err := c.CallTool(ctx, &mcp.CallToolParams{Name: "get_triage_response", Arguments: map[string]any{"response_id": "response-1"}})
	require.NoError(t, err)
	require.False(t, response.IsError)
	body, err := json.Marshal(response.StructuredContent)
	require.NoError(t, err)
	require.JSONEq(t, `{"status":"completed","response":"An ordinary answer"}`, string(body))
	for _, args := range []map[string]any{{}, {"message": " "}, {"message": "hello", "request_id": "old"}} {
		result, err = c.CallTool(ctx, &mcp.CallToolParams{Name: "send_triage_message", Arguments: args})
		require.True(t, err != nil || result.IsError)
	}
	result, err = c.CallTool(ctx, &mcp.CallToolParams{Name: "find_work_items", Arguments: map[string]any{"repository": "demo"}})
	require.True(t, err != nil || result.IsError)
	require.Equal(t, 2, s.calls)
}

func TestMCPRequiredIdentityBeforeService(t *testing.T) {
	for _, header := range []string{"", "Bearer broken", token(`{"actor.ate.dev":{"atespace":"team","actorName":"session-8ea51fb9-ef91-44f3-b27e-617266c69a5d"}}`)} {
		s := &fakeService{}
		ctx, c := session(t, s, header)
		for _, call := range []*mcp.CallToolParams{{Name: "send_triage_message", Arguments: map[string]any{"message": "hello"}}, {Name: "get_triage_response", Arguments: map[string]any{"response_id": "response-1"}}, {Name: "create_work_item", Arguments: map[string]any{"title": "Title", "description": "Details", "repository": "demo"}}, {Name: "complete_work_item", Arguments: map[string]any{"work_item_id": "item-1", "summary": "Done"}}, {Name: "find_work_items", Arguments: map[string]any{}}, {Name: "get_work_item", Arguments: map[string]any{"work_item_id": "item-1"}}} {
			result, err := c.CallTool(ctx, call)
			require.NoError(t, err)
			require.True(t, result.IsError)
		}
		require.Zero(t, s.calls)
	}
}

func TestMCPApplicationErrorsAreToolErrors(t *testing.T) {
	s := &fakeService{err: workitems.ErrUnavailable}
	ctx, c := session(t, s, token(`{"actor.ate.dev":{"atespace":"team","actorName":"session-8ea51fb9-ef91-44f3-b27e-617266c69a5d","actorUID":"uid"}}`))
	result, err := c.CallTool(ctx, &mcp.CallToolParams{Name: "find_work_items", Arguments: map[string]any{}})
	require.NoError(t, err)
	require.True(t, result.IsError)
}
