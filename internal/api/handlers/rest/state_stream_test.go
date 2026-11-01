package rest

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	"github.com/ember-workbench/briquettes/internal/events"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

type streamStates struct {
	mu    sync.Mutex
	state executionapp.State
}

func (s *streamStates) State(context.Context, string) (executionapp.State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state, nil
}

func (s *streamStates) complete() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Execution.State = "completed"
}

type emptyStreamOutput struct{}

func (emptyStreamOutput) ExecutionExists(context.Context, string) error { return nil }
func (emptyStreamOutput) Record(context.Context, string, string) (events.SourceDetail, error) {
	return events.SourceDetail{}, events.ErrNotFound
}

func (emptyStreamOutput) Events(context.Context, events.Filter) (events.EventPage, error) {
	return events.EventPage{Items: []events.Event{}, NextCursor: "1"}, nil
}

func readStateStreamFrame(t *testing.T, reader *bufio.Reader) string {
	t.Helper()
	var frame strings.Builder
	for {
		line, err := reader.ReadString('\n')
		require.NoError(t, err)
		frame.WriteString(line)
		if line == "\n" {
			return frame.String()
		}
	}
}

func TestStreamMultiplexesStateAndOutputWithoutSharingResumeIDs(t *testing.T) {
	states := &streamStates{
		state: executionapp.State{
			Execution:         executionmodel.Execution{ID: "execution", State: "running"},
			ObservationStatus: "collecting",
		},
	}
	initialOutput := events.EventPage{
		Items: []events.Event{
			{
				ID: "message", VisitID: "stored-visit", Cursor: "1",
				ExecutionID: "execution", TemporalExecutionID: "private",
				SessionID: "session", StepID: "step", Visit: 1,
				Source: "codex", Type: "message.completed",
				Payload: json.RawMessage(`{"item":{"id":"one","text":"hello"}}`),
			},
		},
		NextCursor: "1",
	}
	queries := events.NewQueries(emptyStreamOutput{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stream := eventStream{
			ctx:     r.Context(),
			queries: queries,
			states:  states,
			filter:  events.Filter{ExecutionID: "execution", Limit: 100},
			initial: initialOutput,
		}
		if err := stream.VisitStreamExecutionEventsResponse(w); err != nil && r.Context().Err() == nil {
			t.Errorf("stream: %v", err)
		}
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
	require.NoError(t, err)
	response, err := server.Client().Do(request)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(response.Body.Close) // Best-effort cleanup.
	reader := bufio.NewReader(response.Body)

	initial := readStateStreamFrame(t, reader)
	require.Contains(t, initial, "event: execution-state\n")
	require.Contains(t, initial, `"state":"running"`)
	require.NotContains(t, initial, "id: ")

	output := readStateStreamFrame(t, reader)
	require.Contains(t, output, "id: 1\nevent: agent-output\n")
	require.Contains(t, output, `"visit_id":`)
	require.NotContains(t, output, "temporal")

	states.complete()
	changed := readStateStreamFrame(t, reader)
	require.Contains(t, changed, "event: execution-state\n")
	require.Contains(t, changed, `"state":"completed"`)
	require.NotContains(t, changed, "id: ")
}
