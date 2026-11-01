package integration

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/api"
	"github.com/ember-workbench/briquettes/internal/api/database/migrations"
	"github.com/ember-workbench/briquettes/internal/api/handlers/rest"
	executionrepo "github.com/ember-workbench/briquettes/internal/api/repositories/executions"
	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	eventmodel "github.com/ember-workbench/briquettes/internal/events"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

func TestLiveHistoryHandoffReconnectMultipleWatchersAndHeartbeat(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := seededEventRepository(t, pool)
	publish := func(id string) {
		t.Helper()
		record := workerOutputRecord(id)
		require.NoError(t, repo.Ingest(ctx, []eventmodel.Record{record}))
		require.NoError(t, repo.Publish(ctx, id, 0, 1, "processed", "", eventmodel.TransformResult{
			Events: []eventmodel.Event{{Type: "message.completed", Payload: json.RawMessage(`{"text":"` + id + `"}`)}},
		}))
	}
	publish("first")
	server := httptest.NewServer(api.NewHandler(nil, api.Config{
		Executions: executionapp.NewQueries(executionrepo.New(pool), testRegistry(t), nil),
		Token:      "synthetic-ingestion",
		Events:     &rest.EventsConfig{Queries: eventmodel.NewQueries(repo)},
	}))
	defer server.Close()
	client, err := wire.NewClientWithResponses(server.URL, wire.WithRequestEditorFn(func(_ context.Context, r *http.Request) error {
		r.Header.Set("Authorization", "Bearer synthetic-ingestion")
		return nil
	}))
	require.NoError(t, err)
	page, err := client.GetExecutionEventsWithResponse(ctx, "job", nil)
	require.NoError(t, err)
	require.Equal(t, 200, page.StatusCode())
	require.Len(t, page.JSON200.Items, 1)
	open := func(cursor string) (*http.Response, *bufio.Reader) {
		t.Helper()
		response, err := client.StreamExecutionEvents(ctx, "job", &wire.StreamExecutionEventsParams{LastEventID: &cursor})
		require.NoError(t, err)
		require.Equal(t, 200, response.StatusCode)
		require.Equal(t, "text/event-stream", response.Header.Get("Content-Type"))
		t.Cleanup(func() { _ = response.Body.Close() })
		return response, bufio.NewReader(response.Body)
	}
	responseA, readerA := open(page.JSON200.NextCursor)
	defer func(close func() error) { _ = close() }(responseA.Body.Close) // Best-effort cleanup.
	responseB, readerB := open(page.JSON200.NextCursor)
	defer func(close func() error) { _ = close() }(responseB.Body.Close) // Best-effort cleanup.
	publish("second")
	second := readHistoryFrame(t, readerA)
	same := readHistoryFrame(t, readerB)
	require.Equal(t, "second", second.SourceRecordID)
	require.Equal(t, second.Cursor, same.Cursor)
	responseC, readerC := open(second.Cursor)
	defer func(close func() error) { _ = close() }(responseC.Body.Close) // Best-effort cleanup.
	publish("third")
	third := readHistoryFrame(t, readerC)
	require.Equal(t, "third", third.SourceRecordID)
	require.NotEqual(t, second.Cursor, third.Cursor)
	for {
		line, err := readerC.ReadString('\n')
		require.NoError(t, err)
		if line == ": heartbeat\n" {
			break
		}
	}
	cancel()
}

func TestSlowHistoryReaderDisconnectsWithoutBlockingCapture(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := seededEventRepository(t, pool)
	record := workerOutputRecord("large-feed")
	require.NoError(t, repo.Ingest(ctx, []eventmodel.Record{record}))
	events := make([]eventmodel.Event, 1)
	for i := range events {
		events[i] = eventmodel.Event{
			Type:    "message.completed",
			Payload: json.RawMessage(`{"text":"` + strings.Repeat("x", 32768) + `"}`),
		}
	}
	require.NoError(t, repo.Publish(ctx, record.ID, 0, 1, "processed", "", eventmodel.TransformResult{Events: events}))
	active := make(chan struct{}, 1)
	closed := make(chan struct{}, 1)
	server := httptest.NewUnstartedServer(api.NewHandler(nil, api.Config{
		Executions: executionapp.NewQueries(executionrepo.New(pool), testRegistry(t), nil),
		Token:      "synthetic-ingestion",
		Events:     &rest.EventsConfig{Queries: eventmodel.NewQueries(repo)},
	}))
	require.NoError(t, server.Listener.Close())
	serverConnection, connection := net.Pipe()
	server.Listener = &pipeListener{connection: serverConnection, closed: make(chan struct{})}
	server.Config.ConnState = func(connection net.Conn, state http.ConnState) {
		if state == http.StateActive {
			select {
			case active <- struct{}{}:
			default:
			}
		}
		if state == http.StateClosed {
			select {
			case closed <- struct{}{}:
			default:
			}
		}
	}
	server.Start()
	defer server.Close()
	defer func(close func() error) { _ = close() }(connection.Close) // Best-effort cleanup.
	_, err := connection.Write([]byte("GET /api/executions/job/events/stream HTTP/1.1\r\nHost: localhost\r\nAuthorization: Bearer synthetic-ingestion\r\n\r\n"))
	require.NoError(t, err)
	response, err := http.ReadResponse(bufio.NewReader(connection), &http.Request{Method: http.MethodGet})
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(response.Body.Close) // Best-effort cleanup.
	select {
	case <-active:
	case <-time.After(time.Second):
		t.Fatal("stream did not start")
	}
	writeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	require.NoError(t, repo.Ingest(writeCtx, []eventmodel.Record{workerOutputRecord("capture-continues")}))
	select {
	case <-closed:
	case <-time.After(12 * time.Second):
		t.Fatal("slow reader was not disconnected by write deadline")
	}
}

// A pipe has no kernel receive window to absorb the response. It deterministically
// exercises net/http's real write deadlines once the client stops reading.
type pipeListener struct {
	mu         sync.Mutex
	connection net.Conn
	closed     chan struct{}
	once       sync.Once
}

func (l *pipeListener) Accept() (net.Conn, error) {
	l.mu.Lock()
	connection := l.connection
	l.connection = nil
	l.mu.Unlock()
	if connection != nil {
		return connection, nil
	}
	<-l.closed
	return nil, net.ErrClosed
}
func (l *pipeListener) Close() error   { l.once.Do(func() { close(l.closed) }); return nil }
func (l *pipeListener) Addr() net.Addr { return pipeAddress{} }

type pipeAddress struct{}

func (pipeAddress) Network() string { return "pipe" }
func (pipeAddress) String() string  { return "pipe" }

func readHistoryFrame(t *testing.T, reader *bufio.Reader) wire.Event {
	t.Helper()
	var id, name, data string
	for {
		line, err := reader.ReadString('\n')
		require.NoError(t, err)
		switch {
		case strings.HasPrefix(line, "id: "):
			id = strings.TrimSpace(strings.TrimPrefix(line, "id: "))
		case strings.HasPrefix(line, "event: "):
			name = strings.TrimSpace(strings.TrimPrefix(line, "event: "))
		case strings.HasPrefix(line, "data: "):
			data = strings.TrimPrefix(line, "data: ")
		case line == "\n":
			if name == "agent-output" {
				var event wire.Event
				require.NoError(t, json.Unmarshal([]byte(data), &event))
				require.Equal(t, id, event.Cursor)
				return event
			}
			id, name, data = "", "", ""
		}
	}
}
