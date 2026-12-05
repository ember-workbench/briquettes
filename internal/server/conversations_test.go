package server

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/conversations"
)

type conversationProvider struct{}

func (conversationProvider) List(context.Context, string) (conversations.Collection, error) {
	return conversations.Collection{Items: []conversations.Conversation{{ID: "foreman-1", Name: "Ship a fix", Role: "foreman"}}}, nil
}
func (conversationProvider) Create(context.Context, string, string) (conversations.Conversation, error) {
	return conversations.Conversation{ID: "foreman-1", Name: "Ship a fix", Role: "foreman"}, nil
}
func (conversationProvider) Session(_ context.Context, id string) (conversations.Conversation, bool, error) {
	return conversations.Conversation{ID: id, Name: "Ship a fix"}, true, nil
}
func (conversationProvider) History(context.Context, string, string) (conversations.History, error) {
	return conversations.History{Messages: []conversations.Message{}}, nil
}
func (conversationProvider) Send(_ context.Context, id string, r conversations.SendRequest) (conversations.Message, error) {
	return conversations.Message{ID: "task-1", ConversationID: id, Status: "working", Entries: []conversations.Entry{}}, nil
}
func (conversationProvider) Message(_ context.Context, id, task string) (conversations.Message, error) {
	return conversations.Message{ID: task, ConversationID: id, Status: "working", Entries: []conversations.Entry{}}, nil
}
func (conversationProvider) Observe(_ context.Context, _ string, task string, yield func(conversations.Event) error) error {
	return yield(conversations.Event{MessageID: task, Kind: "status"})
}
func TestConversationHTTPContract(t *testing.T) {
	items := &fakeService{}
	service := &conversations.Service{Provider: conversationProvider{}, Items: items}
	h, err := New(items, http.NotFoundHandler(), Options{Conversations: service})
	require.NoError(t, err)
	for _, test := range []struct {
		method, path, body string
		status             int
		contains           string
	}{
		{"GET", "/api/conversations", "", 200, `"foreman-1"`},
		{"POST", "/api/conversations", `{"request_id":"request-1","name":"Ship a fix"}`, 201, `"foreman-1"`},
		{"GET", "/api/conversations/foreman-1", "", 200, `"messages":[]`},
		{"POST", "/api/conversations/foreman-1/messages", `{"request_id":"message-1","text":"Build this"}`, 202, `"status":"working"`},
		{"POST", "/api/conversations/foreman-1/messages", `{"request_id":"message-1","text":" "}`, 400, `"invalid_request"`},
		{"POST", "/api/conversations/foreman-1/messages", `{"text":"hello"}`, 400, `"invalid_request"`},
		{"GET", "/api/conversations/foreman-1/messages/task-1", "", 200, `"id":"task-1"`},
		{"GET", "/api/conversations/foreman-1/messages/task-1/events", "", 200, "event: change"},
	} {
		t.Run(test.method+test.path+test.body, func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
			h.ServeHTTP(w, r)
			require.Equal(t, test.status, w.Code, w.Body.String())
			require.Contains(t, w.Body.String(), test.contains)
		})
	}
}

type cancelStub struct{ id string }

func (c *cancelStub) CancelWorkItem(_ context.Context, id string) error { c.id = id; return nil }
func TestCancellationHTTPReportsRequestedNotStopped(t *testing.T) {
	cancel := &cancelStub{}
	h, err := New(&fakeService{}, http.NotFoundHandler(), Options{Canceler: cancel})
	require.NoError(t, err)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/work-items/item-1/cancel", nil))
	require.Equal(t, 202, w.Code)
	require.JSONEq(t, `{"status":"cancellation_requested"}`, w.Body.String())
	require.Equal(t, "item-1", cancel.id)
}

type observingProvider struct {
	conversationProvider
	started, stopped chan struct{}
}

func (p observingProvider) Observe(ctx context.Context, _ string, _ string, _ func(conversations.Event) error) error {
	close(p.started)
	<-ctx.Done()
	close(p.stopped)
	return ctx.Err()
}
func TestObservationDisconnectReleasesSubscription(t *testing.T) {
	provider := observingProvider{started: make(chan struct{}), stopped: make(chan struct{})}
	items := &fakeService{}
	h, err := New(items, http.NotFoundHandler(), Options{Conversations: &conversations.Service{Provider: provider, Items: items}})
	require.NoError(t, err)
	app := httptest.NewServer(h)
	defer app.Close()
	response, err := http.Get(app.URL + "/api/conversations/foreman-1/messages/task-1/events")
	require.NoError(t, err)
	require.Equal(t, "text/event-stream", response.Header.Get("Content-Type"))
	select {
	case <-provider.started:
	case <-time.After(time.Second):
		t.Fatal("subscription did not start")
	}
	require.NoError(t, response.Body.Close())
	select {
	case <-provider.stopped:
	case <-time.After(time.Second):
		t.Fatal("subscription survived browser disconnect")
	}
}

func TestHTTP2ObservationRemainsOpenUntilIdleHeartbeat(t *testing.T) {
	provider := observingProvider{started: make(chan struct{}), stopped: make(chan struct{})}
	items := &fakeService{}
	h, err := New(items, http.NotFoundHandler(), Options{Conversations: &conversations.Service{Provider: provider, Items: items}})
	require.NoError(t, err)
	app := httptest.NewUnstartedServer(h)
	app.EnableHTTP2 = true
	app.StartTLS()
	defer app.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, app.URL+"/api/conversations/foreman-1/messages/task-1/events", nil)
	require.NoError(t, err)
	response, err := app.Client().Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, 2, response.ProtoMajor)
	scanner := bufio.NewScanner(response.Body)
	found := false
	for scanner.Scan() {
		if scanner.Text() == "event: heartbeat" {
			found = true
			break
		}
	}
	require.NoError(t, scanner.Err())
	require.True(t, found, "HTTP/2 stream ended before its idle heartbeat")
}

func (conversationProvider) Pending(context.Context, string) ([]conversations.Message, error) {
	return nil, nil
}

type toolConversationProvider struct{ conversationProvider }

func (toolConversationProvider) Message(_ context.Context, id, task string) (conversations.Message, error) {
	return conversations.Message{
		ID: task, ConversationID: id, Status: conversations.StatusWorking,
		Entries: []conversations.Entry{
			{ID: "call", Role: conversations.SpeakerAgent, Kind: conversations.EntryTool,
				ToolName: "read_skill", Text: "raw call"},
			{ID: "result", Role: conversations.SpeakerAgent, Kind: conversations.EntryTool,
				ToolName: "read_skill", Text: "raw result"},
			{ID: "unknown", Role: conversations.SpeakerAgent, Kind: conversations.EntryTool, Text: "raw unknown"},
		},
	}, nil
}

func TestConversationHTTPPreservesNormalizedToolNames(t *testing.T) {
	t.Parallel()
	items := &fakeService{}
	service := &conversations.Service{Provider: toolConversationProvider{}, Items: items}
	h, err := New(items, http.NotFoundHandler(), Options{Conversations: service})
	require.NoError(t, err)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/api/conversations/foreman-1/messages/task-1", nil)
	h.ServeHTTP(w, r)
	require.Equal(t, http.StatusOK, w.Code)
	require.JSONEq(t, `{
		"id":"task-1", "conversation_id":"foreman-1", "status":"working",
		"entries":[
			{"id":"call","role":"agent","kind":"tool","tool_name":"read_skill","text":"raw call"},
			{"id":"result","role":"agent","kind":"tool","tool_name":"read_skill","text":"raw result"},
			{"id":"unknown","role":"agent","kind":"tool","text":"raw unknown"}
		]
	}`, w.Body.String())
}
