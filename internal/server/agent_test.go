package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"iter"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient"
	"github.com/a2aproject/a2a-go/v2/a2asrv"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/delegations"
)

func TestResponseWebhookRecordsOnlyReadyStatus(t *testing.T) {
	var seen []delegations.ExpertResponseEvent
	service := &fakeService{recorded: func(_ context.Context, id string, event delegations.ExpertResponseEvent) error {
		require.Equal(t, "item-1", id)
		seen = append(seen, event)
		return nil
	}}
	handler, err := newFixture(service, http.NotFoundHandler())
	require.NoError(t, err)
	const path = "/api/work-items/item-1/delegations/request-1/responses"
	for _, state := range []string{"TASK_STATE_WORKING", "TASK_STATE_COMPLETED", "TASK_STATE_INPUT_REQUIRED"} {
		w := httptest.NewRecorder()
		body := `{"statusUpdate":{"taskId":"task-1","contextId":"session-1","status":{"state":"` + state + `"}}}`
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
		require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	}
	require.Len(t, seen, 2)
	for i, state := range []string{"TASK_STATE_COMPLETED", "TASK_STATE_INPUT_REQUIRED"} {
		require.Equal(t, delegations.ID("request-1"), seen[i].DelegationID)
		require.JSONEq(t, `{"statusUpdate":{"taskId":"task-1","contextId":"session-1","status":{"state":"`+state+`"}}}`, string(seen[i].Payload))
	}
}

func TestNativeQuestionsAndCompletionKeepDistinctEventIdentities(t *testing.T) {
	var seen []delegations.ExpertResponseEvent
	service := &fakeService{recorded: func(_ context.Context, _ string, event delegations.ExpertResponseEvent) error {
		seen = append(seen, event)
		return nil
	}}
	handler, err := newFixture(service, http.NotFoundHandler())
	require.NoError(t, err)
	for _, status := range []string{
		`{"state":"TASK_STATE_INPUT_REQUIRED","timestamp":"2026-11-22T01:00:00Z","message":{"messageId":"question-1","role":"ROLE_AGENT","parts":[{"text":"Which branch?"}]}}`,
		`{"state":"TASK_STATE_INPUT_REQUIRED","timestamp":"2026-11-22T01:00:00Z","message":{"messageId":"question-1","role":"ROLE_AGENT","parts":[{"text":"Which branch?"}]}}`,
		`{"state":"TASK_STATE_INPUT_REQUIRED","timestamp":"2026-11-22T01:01:00Z","message":{"messageId":"question-2","role":"ROLE_AGENT","parts":[{"text":"Which test?"}]}}`,
		`{"state":"TASK_STATE_COMPLETED","timestamp":"2026-11-22T01:02:00Z"}`,
	} {
		body := `{"statusUpdate":{"taskId":"task-1","contextId":"session-1","status":` + status + `}}`
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/work-items/item-1/delegations/request-1/responses", strings.NewReader(body)))
		require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	}
	require.Len(t, seen, 4)
	require.Equal(t, seen[0].Payload, seen[1].Payload)
	require.NotEqual(t, seen[1].Payload, seen[2].Payload)
	require.NotEqual(t, seen[2].Payload, seen[3].Payload)
}

type agentStub struct {
	a2asrv.RequestHandler
	observe func(context.Context, *a2a.SubscribeToTaskRequest) iter.Seq2[a2a.Event, error]
}

func (a agentStub) SubscribeToTask(ctx context.Context, r *a2a.SubscribeToTaskRequest) iter.Seq2[a2a.Event, error] {
	return a.observe(ctx, r)
}

func (a agentStub) SendMessage(_ context.Context, r *a2a.SendMessageRequest) (a2a.SendMessageResult, error) {
	return &a2a.Task{ID: "task-1", ContextID: "context-1", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}, History: []*a2a.Message{r.Message}}, nil
}

func TestObservationDisconnectReleasesSubscription(t *testing.T) {
	started, stopped := make(chan struct{}), make(chan struct{})
	stub := agentStub{observe: func(ctx context.Context, r *a2a.SubscribeToTaskRequest) iter.Seq2[a2a.Event, error] {
		return func(yield func(a2a.Event, error) bool) {
			close(started)
			defer close(stopped)
			if !yield(&a2a.TaskStatusUpdateEvent{TaskID: r.ID, ContextID: "context-1", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}}, nil) {
				return
			}
			<-ctx.Done()
		}
	}}
	h, err := newFixture(&fakeService{}, http.NotFoundHandler(), Options{Agent: NewAgentHandler(stub)})
	require.NoError(t, err)
	app := httptest.NewServer(h)
	defer app.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client := a2aclient.NewJSONRPCTransport(app.URL+"/api/a2a", app.Client())
	for event, err := range client.SubscribeToTask(ctx, a2aclient.ServiceParams{}, &a2a.SubscribeToTaskRequest{ID: "task-1"}) {
		require.NoError(t, err)
		require.Equal(t, a2a.TaskID("task-1"), event.TaskInfo().TaskID)
		break
	}
	<-started
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("subscription survived client disconnect")
	}
}

func TestObservationFailureReturnsProtocolError(t *testing.T) {
	stub := agentStub{observe: func(context.Context, *a2a.SubscribeToTaskRequest) iter.Seq2[a2a.Event, error] {
		return func(yield func(a2a.Event, error) bool) { yield(nil, a2a.ErrTaskNotFound) }
	}}
	h, err := newFixture(&fakeService{}, http.NotFoundHandler(), Options{Agent: NewAgentHandler(stub)})
	require.NoError(t, err)
	app := httptest.NewServer(h)
	defer app.Close()
	client := a2aclient.NewJSONRPCTransport(app.URL+"/api/a2a", app.Client())
	var failures []error
	for _, err := range client.SubscribeToTask(t.Context(), a2aclient.ServiceParams{}, &a2a.SubscribeToTaskRequest{ID: "missing"}) {
		failures = append(failures, err)
	}
	require.Len(t, failures, 1)
	require.ErrorIs(t, failures[0], a2a.ErrTaskNotFound)
}

type failingStreamWriter struct {
	*httptest.ResponseRecorder
	writes int
}

func (w *failingStreamWriter) Write(body []byte) (int, error) {
	w.writes++
	if w.writes > 1 {
		return 0, errors.New("stream connection failed")
	}
	return w.ResponseRecorder.Write(body)
}

func TestStreamWriteFailureDoesNotAttemptJSONFallback(t *testing.T) {
	stub := agentStub{observe: func(context.Context, *a2a.SubscribeToTaskRequest) iter.Seq2[a2a.Event, error] {
		return func(yield func(a2a.Event, error) bool) {
			for range 3 {
				if !yield(&a2a.TaskStatusUpdateEvent{TaskID: "task-1", ContextID: "context-1", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}}, nil) {
					return
				}
			}
		}
	}}
	h, err := newFixture(&fakeService{}, http.NotFoundHandler(), Options{Agent: NewAgentHandler(stub)})
	require.NoError(t, err)
	w := &failingStreamWriter{ResponseRecorder: httptest.NewRecorder()}
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/a2a", strings.NewReader(`{"jsonrpc":"2.0","id":"stream-1","method":"SubscribeToTask","params":{"id":"task-1"}}`)))
	require.Equal(t, 2, w.writes)
	require.NotContains(t, w.Body.String(), `"code":"unavailable"`)
}

func TestAgentInvalidJSONUsesProtocolError(t *testing.T) {
	h, err := newFixture(&fakeService{}, http.NotFoundHandler(), Options{Agent: NewAgentHandler(agentStub{})})
	require.NoError(t, err)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/a2a", strings.NewReader(`{"jsonrpc":`)))
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"code":-32700`)
}

func TestAgentCardDiscoveryAcrossTLSProxy(t *testing.T) {
	h, err := newFixture(&fakeService{}, http.NotFoundHandler(), Options{Agent: NewAgentHandler(agentStub{})})
	require.NoError(t, err)
	for _, test := range []struct{ origin, forwarded, want string }{
		{"http://briquettes.example", "", "https://briquettes.example/api/a2a"},
		{"https://briquettes.example", "", "https://briquettes.example/api/a2a"},
		{"http://briquettes.example", "https", "https://briquettes.example/api/a2a"},
		{"http://other.example", "untrusted-scheme", "https://briquettes.example/api/a2a"},
	} {
		request := httptest.NewRequest(http.MethodGet, test.origin+"/.well-known/agent-card.json", nil)
		request.Header.Set("X-Forwarded-Proto", test.forwarded)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, request)
		require.Equal(t, http.StatusOK, w.Code)
		var card struct {
			Interfaces []struct {
				URL     string `json:"url"`
				Binding string `json:"protocolBinding"`
				Version string `json:"protocolVersion"`
			} `json:"supportedInterfaces"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &card))
		require.Len(t, card.Interfaces, 1)
		require.Equal(t, test.want, card.Interfaces[0].URL)
		require.Equal(t, "JSONRPC", card.Interfaces[0].Binding)
		require.Equal(t, "1.0", card.Interfaces[0].Version)
	}
	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodOptions} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, "/api/a2a", nil))
		require.Equal(t, http.StatusMethodNotAllowed, w.Code, method)
	}
}

func TestIdleHTTP2ObservationKeepsAliveAndResumes(t *testing.T) {
	release := make(chan struct{})
	stopped := make(chan struct{})
	stub := agentStub{observe: func(ctx context.Context, r *a2a.SubscribeToTaskRequest) iter.Seq2[a2a.Event, error] {
		return func(yield func(a2a.Event, error) bool) {
			defer close(stopped)
			if !yield(&a2a.TaskStatusUpdateEvent{TaskID: r.ID, ContextID: "context-1", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}}, nil) {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-release:
			}
			yield(&a2a.TaskStatusUpdateEvent{TaskID: r.ID, ContextID: "context-1", Status: a2a.TaskStatus{State: a2a.TaskStateCompleted}}, nil)
		}
	}}
	h, err := newFixture(&fakeService{}, http.NotFoundHandler(), Options{Agent: NewAgentHandler(stub)})
	require.NoError(t, err)
	app := httptest.NewUnstartedServer(h)
	app.EnableHTTP2 = true
	app.StartTLS()
	defer app.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, app.URL+"/api/a2a", strings.NewReader(`{"jsonrpc":"2.0","id":"idle","method":"SubscribeToTask","params":{"id":"task-1"}}`))
	require.NoError(t, err)
	response, err := app.Client().Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, 2, response.ProtoMajor)
	scanner := bufio.NewScanner(response.Body)
	heartbeat := false
	for scanner.Scan() {
		if scanner.Text() == ": keep-alive" {
			heartbeat = true
			break
		}
	}
	require.NoError(t, scanner.Err())
	require.True(t, heartbeat, "production transport must keep an idle stream alive")
	close(release)
	completed := false
	for scanner.Scan() {
		if strings.Contains(scanner.Text(), "TASK_STATE_COMPLETED") {
			completed = true
			break
		}
	}
	require.NoError(t, scanner.Err())
	require.True(t, completed, "idle observation must resume after the write deadline interval")
	cancel()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("observation did not stop")
	}
}

type deadlineStreamWriter struct {
	*httptest.ResponseRecorder
	deadline     time.Time
	deadlines    []time.Time
	writeBounded bool
	flushBounded bool
	flushErr     error
}

func (w *deadlineStreamWriter) SetWriteDeadline(value time.Time) error {
	w.deadline = value
	w.deadlines = append(w.deadlines, value)
	return nil
}

func (w *deadlineStreamWriter) Write(body []byte) (int, error) {
	w.writeBounded = !w.deadline.IsZero()
	return w.ResponseRecorder.Write(body)
}

func (w *deadlineStreamWriter) FlushError() error {
	w.flushBounded = !w.deadline.IsZero()
	return w.flushErr
}

func TestAgentWritesBoundAndClearDeadlinesAndCancelOnFlushFailure(t *testing.T) {
	raw := &deadlineStreamWriter{ResponseRecorder: httptest.NewRecorder()}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	writer := &agentWriter{ResponseWriter: raw, controller: http.NewResponseController(raw), cancel: cancel}
	_, err := writer.Write([]byte("event"))
	require.NoError(t, err)
	require.True(t, raw.writeBounded)
	require.True(t, raw.deadline.IsZero())
	require.WithinDuration(t, time.Now().Add(10*time.Second), raw.deadlines[0], time.Second)
	require.NoError(t, writer.FlushError())
	require.True(t, raw.flushBounded)
	require.True(t, raw.deadline.IsZero())
	raw.flushErr = errors.New("subscriber stopped reading")
	writer.Flush()
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	_, err = writer.Write([]byte("later"))
	require.ErrorIs(t, err, raw.flushErr)
}
