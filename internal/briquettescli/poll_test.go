package briquettescli

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestQueuedRunKeepsPolling(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"execution_id":"run","plan_id":"plan","state":"queued"}`))
	}))
	defer server.Close()
	client, err := newExecutionClient(server.URL, false)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err = waitForExecution(ctx, client, "run")
	require.ErrorIs(t, err, context.DeadlineExceeded, "queued is not terminal")
}

func TestCompletedExecutionDoesNotInterpretWorkflowOutcome(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"execution_id":"example","state":"completed","execution_result":{"outcome":"changes_requested","visits":[]}}`))
	}))
	defer server.Close()
	client, err := newExecutionClient(server.URL, false)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	code, err := waitForExecution(ctx, client, "example")
	require.NoError(t, err)
	require.Zero(t, code, "the client reports execution state; the workflow owns its business outcomes")
}
