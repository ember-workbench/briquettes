package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/experts"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/repositories"
	"github.com/ember-workbench/briquettes/internal/sandboxes"
	"github.com/ember-workbench/briquettes/internal/signedtoken"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

type fakeService struct {
	repositories []repositories.Repository
	item         workitems.WorkItem
	calls        int
	caller       workitems.Attribution
	message      experts.MessageRequest
	responseTask string
	err          error
}

func (s *fakeService) SendExpertMessage(_ context.Context, r experts.MessageRequest, a workitems.Attribution) (experts.MessageResponse, error) {
	s.calls++
	s.caller = a
	s.message = r
	return experts.MessageResponse{TaskID: "response-1"}, s.err
}
func (s *fakeService) GetExpertResponse(_ context.Context, r experts.ResponseRequest, a workitems.Attribution) (experts.Response, error) {
	s.calls++
	s.caller = a
	s.responseTask = r.TaskID
	return experts.Response{Status: "completed", Response: "An ordinary answer"}, s.err
}
func (s *fakeService) ListExperts(context.Context) ([]experts.Expert, error) {
	s.calls++
	return []experts.Expert{{ID: "release-spec", Description: "Spec clarifies requirements."}}, s.err
}
func (s *fakeService) ListRepositories(context.Context) ([]repositories.Repository, error) {
	s.calls++
	return s.repositories, s.err
}
func (s *fakeService) FindWorkItems(context.Context) ([]workitems.WorkItem, error) {
	s.calls++
	return []workitems.WorkItem{}, s.err
}
func (s *fakeService) GetConversationWorkItem(_ context.Context, a workitems.Attribution) (workitems.WorkItem, error) {
	s.calls++
	s.caller = a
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
	return s.item, s.err
}

type headersTransport struct{ header string }

func token(body string) string { return body }

func fakeAuthentication(_ context.Context, headers http.Header) (Caller, error) {
	var claim struct {
		Actor struct {
			Name string `json:"actorName"`
			UID  string `json:"actorUID"`
		} `json:"actor.ate.dev"`
	}
	if json.Unmarshal([]byte(headers.Get("Authorization")), &claim) != nil || claim.Actor.UID == "" {
		return Caller{}, signedtoken.ErrInvalid
	}
	return Caller{Foreman: claim.Actor.UID != "expert-uid", SandboxWriter: true, Attribution: workitems.Attribution{
		ActorID: claim.Actor.UID, ActorName: claim.Actor.Name, SessionID: strings.TrimPrefix(claim.Actor.Name, "session-"),
	}}, nil
}

func (h headersTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", h.header)
	return http.DefaultTransport.RoundTrip(r)
}

func session(t *testing.T, s *fakeService, header string) (context.Context, *mcp.ClientSession) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	server := httptest.NewServer(New(s, nil, fakeAuthentication))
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
		if strings.HasPrefix(tool.Name, "br_sandbox_") {
			require.Nil(t, tool.OutputSchema)
		} else {
			require.NotNil(t, tool.OutputSchema)
		}
		b, err := json.Marshal(tool.InputSchema)
		require.NoError(t, err)
		require.Contains(t, string(b), `"additionalProperties":false`)
	}
	sort.Strings(names)
	require.Equal(t, []string{"br_complete_work_item", "br_create_work_item", "br_find_work_items", "br_get_expert_response", "br_get_sandbox", "br_get_work_item", "br_list_experts", "br_list_repositories", "br_request_sandbox", "br_sandbox_bash", "br_sandbox_cancel_command", "br_sandbox_edit_file", "br_sandbox_grep_file", "br_sandbox_list_files", "br_sandbox_read_command", "br_sandbox_read_file", "br_sandbox_write_file", "br_send_expert_message"}, names)
	result, err := c.CallTool(ctx, &mcp.CallToolParams{Name: "br_send_expert_message", Arguments: map[string]any{"expert_id": "release-spec", "message": "Question"}})
	require.NoError(t, err)
	require.False(t, result.IsError)
	require.Equal(t, 1, s.calls)
	require.Equal(t, experts.MessageRequest{ExpertID: "release-spec", Message: "Question"}, s.message)
	require.Equal(t, "uid", s.caller.ActorID)
	require.Equal(t, "session-8ea51fb9-ef91-44f3-b27e-617266c69a5d", s.caller.ActorName)
	response, err := c.CallTool(ctx, &mcp.CallToolParams{Name: "br_get_expert_response", Arguments: map[string]any{"task_id": "response-1"}})
	require.NoError(t, err)
	require.False(t, response.IsError)
	require.Equal(t, "response-1", s.responseTask)
	body, err := json.Marshal(response.StructuredContent)
	require.NoError(t, err)
	require.JSONEq(t, `{"status":"completed","response":"An ordinary answer"}`, string(body))
	for _, args := range []map[string]any{{}, {"message": "hello"}, {"expert_id": " ", "message": "hello"}, {"expert_id": "spec", "message": " "}, {"expert_id": "spec", "message": "hello", "response_id": "old"}} {
		result, err = c.CallTool(ctx, &mcp.CallToolParams{Name: "br_send_expert_message", Arguments: args})
		require.True(t, err != nil || result.IsError)
	}
	result, err = c.CallTool(ctx, &mcp.CallToolParams{Name: "br_find_work_items", Arguments: map[string]any{"repository": "demo"}})
	require.True(t, err != nil || result.IsError)
	require.Equal(t, 2, s.calls)
}

func TestMCPRequiredIdentityBeforeService(t *testing.T) {
	for _, header := range []string{"", "Bearer broken", token(`{"actor.ate.dev":{"atespace":"team","actorName":"session-8ea51fb9-ef91-44f3-b27e-617266c69a5d"}}`)} {
		s := &fakeService{}
		request := httptest.NewRequest(http.MethodPost, "/mcp", nil)
		request.Header.Set("Authorization", header)
		response := httptest.NewRecorder()
		New(s, nil, fakeAuthentication).ServeHTTP(response, request)
		require.Equal(t, http.StatusUnauthorized, response.Code)
		require.Zero(t, s.calls)
	}
}

func TestMCPApplicationErrorsAreToolErrors(t *testing.T) {
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(logging.NewHandler(slog.NewJSONHandler(&output, nil))))
	t.Cleanup(func() { slog.SetDefault(previous) })
	cause := errors.New("private gateway diagnostic")
	s := &fakeService{err: fmt.Errorf("coordination failed: %w", errors.Join(workitems.ErrUnavailable, cause))}
	ctx, c := session(t, s, token(`{"actor.ate.dev":{"atespace":"team","actorName":"session-8ea51fb9-ef91-44f3-b27e-617266c69a5d","actorUID":"uid"}}`))
	result, err := c.CallTool(ctx, &mcp.CallToolParams{Name: "br_find_work_items", Arguments: map[string]any{}})
	require.NoError(t, err)
	require.True(t, result.IsError)
	body, err := json.Marshal(result.Content)
	require.NoError(t, err)
	require.NotContains(t, string(body), "private gateway diagnostic")
	require.Equal(t, 1, strings.Count(output.String(), `"level":"ERROR"`))
	require.Contains(t, output.String(), "private gateway diagnostic")
	require.Contains(t, output.String(), `"tool":"br_find_work_items"`)
}

func TestMCPExpertDiscovery(t *testing.T) {
	s := &fakeService{}
	ctx, c := session(t, s, token(`{"actor.ate.dev":{"atespace":"team","actorName":"session-8ea51fb9-ef91-44f3-b27e-617266c69a5d","actorUID":"uid"}}`))
	result, err := c.CallTool(ctx, &mcp.CallToolParams{Name: "br_list_experts", Arguments: map[string]any{}})
	require.NoError(t, err)
	require.False(t, result.IsError)
	body, err := json.Marshal(result.StructuredContent)
	require.NoError(t, err)
	require.JSONEq(t, `{"experts":[{"expert_id":"release-spec","description":"Spec clarifies requirements."}]}`, string(body))
	for _, args := range []any{json.RawMessage("null"), map[string]any{"work_item_id": "other"}} {
		result, err := c.CallTool(ctx, &mcp.CallToolParams{Name: "br_list_experts", Arguments: args})
		require.True(t, err != nil || result.IsError)
	}
	for _, args := range []map[string]any{{}, {"task_id": " "}, {"task_id": "handle", "expert_id": "other"}} {
		result, err := c.CallTool(ctx, &mcp.CallToolParams{Name: "br_get_expert_response", Arguments: args})
		require.True(t, err != nil || result.IsError)
	}
	require.Equal(t, 1, s.calls)
}

func TestMCPExpertToolsRequireForeman(t *testing.T) {
	s := &fakeService{}
	ctx, c := session(t, s, token(`{"actor.ate.dev":{"atespace":"team","actorName":"session-8ea51fb9-ef91-44f3-b27e-617266c69a5d","actorUID":"expert-uid"}}`))
	for _, call := range []*mcp.CallToolParams{
		{Name: "br_list_experts"},
		{Name: "br_send_expert_message", Arguments: map[string]any{"expert_id": "spec", "message": "Delegation"}},
		{Name: "br_get_expert_response", Arguments: map[string]any{"task_id": "task"}},
	} {
		result, err := c.CallTool(ctx, call)
		require.NoError(t, err)
		require.True(t, result.IsError)
	}
	require.Zero(t, s.calls)
}

func TestWorkItemToolsDoNotAcceptIDs(t *testing.T) {
	s := &fakeService{item: workitems.WorkItem{ID: "item-1", Title: "Owned item", Status: "completed", Summary: "Done", Experts: map[string]workitems.ExpertSession{}}}
	ctx, c := session(t, s, token(`{"actor.ate.dev":{"atespace":"team","actorName":"session-8ea51fb9-ef91-44f3-b27e-617266c69a5d","actorUID":"uid"}}`))
	for _, call := range []*mcp.CallToolParams{
		{Name: "br_get_work_item", Arguments: map[string]any{}},
		{Name: "br_complete_work_item", Arguments: map[string]any{"summary": "Done"}},
	} {
		result, err := c.CallTool(ctx, call)
		require.NoError(t, err)
		require.False(t, result.IsError)
		body, err := json.Marshal(result.StructuredContent)
		require.NoError(t, err)
		var item workitems.WorkItem
		require.NoError(t, json.Unmarshal(body, &item))
		require.Equal(t, s.item, item)
		require.Equal(t, "uid", s.caller.ActorID)
	}
	for _, call := range []*mcp.CallToolParams{
		{Name: "br_get_work_item", Arguments: map[string]any{"work_item_id": "other-item"}},
		{Name: "br_complete_work_item", Arguments: map[string]any{"work_item_id": "other-item", "summary": "Done"}},
	} {
		result, err := c.CallTool(ctx, call)
		require.True(t, err != nil || result.IsError)
	}
	require.Equal(t, 2, s.calls)
}

func (s *fakeService) RequestSandbox(_ context.Context, a workitems.Attribution) (sandboxes.RequestResponse, error) {
	s.calls++
	s.caller = a
	return sandboxes.RequestResponse{Status: "preparing"}, s.err
}

func TestSandboxToolSchemasRejectInfrastructureSelectors(t *testing.T) {
	s := &fakeService{}
	ctx, c := session(t, s, token(`{"actor.ate.dev":{"atespace":"team","actorName":"session-8ea51fb9-ef91-44f3-b27e-617266c69a5d","actorUID":"uid"}}`))
	for name, args := range map[string]map[string]any{
		"br_request_sandbox": {"repository": "demo"}, "br_get_sandbox": {"sandbox_id": "other"},
		"br_sandbox_read_file":      {"file_path": "README.md", "sandbox_id": "other"},
		"br_sandbox_write_file":     {"file_path": "README.md", "content": "", "work_item_id": "other"},
		"br_sandbox_edit_file":      {"file_path": "README.md", "old_string": "a", "new_string": "b", "sandbox_id": "other"},
		"br_sandbox_list_files":     {"sandbox_id": "other"},
		"br_sandbox_grep_file":      {"path": ".", "pattern": "a", "sandbox_id": "other"},
		"br_sandbox_bash":           {"command": "true", "wait_seconds": 31},
		"br_sandbox_read_command":   {"handle": "x", "stdout_offset": -1},
		"br_sandbox_cancel_command": {"handle": "x", "sandbox_id": "other"},
	} {
		result, err := c.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		require.True(t, err != nil || result.IsError, name)
	}
	require.Zero(t, s.calls)
	result, err := c.CallTool(ctx, &mcp.CallToolParams{Name: "br_request_sandbox", Arguments: map[string]any{}})
	require.NoError(t, err)
	require.False(t, result.IsError)
	require.Equal(t, 1, s.calls)
}

func TestMCPNamesDoNotCollideWithKagentTools(t *testing.T) {
	// External contract: kagent v1.0.0 built-ins and core sandbox MCP tools
	// must coexist with Briquettes tools in the flat ADK tool registry.
	nativeTools := map[string]bool{
		"read_file":              true,
		"write_file":             true,
		"edit_file":              true,
		"list_files":             true,
		"grep_file":              true,
		"bash":                   true,
		"ask_user":               true,
		"list_sandbox_templates": true,
		"create_sandbox":         true,
		"list_sandboxes":         true,
		"get_sandbox":            true,
		"suspend_sandbox":        true,
		"resume_sandbox":         true,
		"delete_sandbox":         true,
		"read_sandbox_file":      true,
		"write_sandbox_file":     true,
		"start_sandbox_process":  true,
		"get_sandbox_process":    true,
		"kill_sandbox_process":   true,
		"read_sandbox_outputs":   true,
	}
	ctx, c := session(t, &fakeService{}, token(`{"actor.ate.dev":{"atespace":"team","actorName":"session-8ea51fb9-ef91-44f3-b27e-617266c69a5d","actorUID":"uid"}}`))
	list, err := c.ListTools(ctx, nil)
	require.NoError(t, err)
	for _, tool := range list.Tools {
		require.True(t, strings.HasPrefix(tool.Name, "br_"), "Briquettes MCP tool %q must use the br_ namespace", tool.Name)
		require.False(t, nativeTools[tool.Name], "Briquettes MCP tool %q collides with a native kagent tool", tool.Name)
	}
}

func TestWorkItemToolsRetainSandboxLifecycle(t *testing.T) {
	for _, state := range []string{"preparing", "prepared", "deleting", "deleted", "error", ""} {
		t.Run(state, func(t *testing.T) {
			s := &fakeService{item: workitems.WorkItem{ID: "closed", Status: "completed", Summary: "Done", Experts: map[string]workitems.ExpertSession{}}}
			if state != "" {
				s.item.Sandbox = &workitems.Sandbox{Status: state, Error: "Bounded public explanation."}
			}
			ctx, c := session(t, s, token(`{"actor.ate.dev":{"atespace":"team","actorName":"session-8ea51fb9-ef91-44f3-b27e-617266c69a5d","actorUID":"uid"}}`))
			for _, call := range []*mcp.CallToolParams{
				{Name: "br_get_work_item", Arguments: map[string]any{}},
				{Name: "br_complete_work_item", Arguments: map[string]any{"summary": "Done"}},
			} {
				result, err := c.CallTool(ctx, call)
				require.NoError(t, err)
				require.False(t, result.IsError)
				body, err := json.Marshal(result.StructuredContent)
				require.NoError(t, err)
				var item workitems.WorkItem
				require.NoError(t, json.Unmarshal(body, &item))
				require.Equal(t, s.item.Sandbox, item.Sandbox)
				require.NotContains(t, string(body), "sandbox_cleanup")
				require.NotContains(t, string(body), "sandbox_id")
			}
		})
	}
}

func TestMCPListRepositories(t *testing.T) {
	for _, row := range []struct {
		name         string
		repositories []repositories.Repository
		want         string
	}{
		{name: "configured", repositories: []repositories.Repository{
			{Name: "alpha", URL: "https://github.com/example/a.git"},
			{Name: "zebra", URL: "https://github.com/example/z.git"},
		}, want: `{"repositories":[{"name":"alpha","url":"https://github.com/example/a.git"},{"name":"zebra","url":"https://github.com/example/z.git"}]}`},
		{name: "empty", want: `{"repositories":[]}`},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := &fakeService{repositories: row.repositories}
			ctx, c := session(t, s, token(`{"actor.ate.dev":{"atespace":"team","actorName":"session-8ea51fb9-ef91-44f3-b27e-617266c69a5d","actorUID":"uid"}}`))
			result, err := c.CallTool(ctx, &mcp.CallToolParams{Name: "br_list_repositories", Arguments: map[string]any{}})
			require.NoError(t, err)
			require.False(t, result.IsError)
			body, err := json.Marshal(result.StructuredContent)
			require.NoError(t, err)
			require.JSONEq(t, row.want, string(body))
			require.Len(t, result.Content, 1)
			require.JSONEq(t, row.want, result.Content[0].(*mcp.TextContent).Text)
			require.Equal(t, 1, s.calls)
			for _, args := range []any{map[string]any{"repository": "alpha"}, map[string]any{"work_item_id": "item"}, []any{}, "invalid"} {
				result, err := c.CallTool(ctx, &mcp.CallToolParams{Name: "br_list_repositories", Arguments: args})
				require.True(t, err != nil || result.IsError)
			}
			require.Equal(t, 1, s.calls)
		})
	}
}

func TestMCPListRepositoriesArgumentPresence(t *testing.T) {
	for _, row := range []struct {
		name      string
		arguments any
		rejected  bool
	}{
		{name: "explicit null", arguments: json.RawMessage("null"), rejected: true},
		{name: "whitespace null", arguments: json.RawMessage(" \n null \t "), rejected: true},
		{name: "empty object", arguments: json.RawMessage("{}")},
		{name: "omitted"},
	} {
		t.Run(row.name, func(t *testing.T) {
			s := &fakeService{}
			ctx, c := session(t, s, token(`{"actor.ate.dev":{"atespace":"team","actorName":"session-8ea51fb9-ef91-44f3-b27e-617266c69a5d","actorUID":"uid"}}`))
			result, err := c.CallTool(ctx, &mcp.CallToolParams{
				Name:      "br_list_repositories",
				Arguments: row.arguments,
			})
			require.NoError(t, err)
			require.Equal(t, row.rejected, result.IsError)
			if row.rejected {
				require.Zero(t, s.calls)
				return
			}
			require.Equal(t, 1, s.calls)
		})
	}
}

func TestMCPListRepositoriesSchemas(t *testing.T) {
	ctx, c := session(t, &fakeService{}, `{"actor.ate.dev":{"actorName":"session-8ea51fb9-ef91-44f3-b27e-617266c69a5d","actorUID":"uid"}}`)
	list, err := c.ListTools(ctx, nil)
	require.NoError(t, err)
	for _, tool := range list.Tools {
		if tool.Name != "br_list_repositories" {
			continue
		}
		input, err := json.Marshal(tool.InputSchema)
		require.NoError(t, err)
		require.JSONEq(t, `{"type":"object","properties":{},"additionalProperties":false}`, string(input))
		output, err := json.Marshal(tool.OutputSchema)
		require.NoError(t, err)
		var schema map[string]any
		require.NoError(t, json.Unmarshal(output, &schema))
		require.Equal(t, "object", schema["type"])
		require.Equal(t, []any{"repositories"}, schema["required"])
		properties := schema["properties"].(map[string]any)
		require.Len(t, properties, 1)
		collection := properties["repositories"].(map[string]any)
		// The SDK infers nullable slices; runtime results must still always be arrays.
		require.ElementsMatch(t, []any{"null", "array"}, collection["type"])
		item := collection["items"].(map[string]any)
		require.Equal(t, "object", item["type"])
		require.ElementsMatch(t, []any{"name", "url"}, item["required"])
		require.Equal(t, map[string]any{"name": map[string]any{"type": "string"}, "url": map[string]any{"type": "string"}}, item["properties"])
		require.Contains(t, tool.Description, "br_create_work_item")
		require.Contains(t, tool.Description, "exact name")
		require.Contains(t, tool.Description, "url")
		require.Contains(t, tool.Description, "live")
		return
	}
	t.Fatal("br_list_repositories missing")
}
