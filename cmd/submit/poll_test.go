package main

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
		_, _ = w.Write([]byte(`{"run_id":"run","plan_id":"plan","state":"queued"}`))
	}))
	defer server.Close()
	client, err := newRunClient(server.URL, false)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err = waitForRun(ctx, client, "run")
	require.ErrorIs(t, err, context.DeadlineExceeded, "queued is not terminal")
}
