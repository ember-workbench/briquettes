package briquettescli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
	"github.com/stretchr/testify/require"
)

func TestStreamPreservesSSEFramesAndCursorFilters(t *testing.T) {
	const frames = ": heartbeat\n\nevent: execution-state\ndata: {\"execution_id\":\"e1\"}\n\nid: 18\nevent: agent-output\ndata: {\"text\":\"hello\"}\n\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/executions/e1/events/stream", r.URL.Path)
		require.Equal(t, "17", r.URL.Query().Get("cursor"))
		require.Equal(t, "s1", r.URL.Query().Get("session_id"))
		require.Equal(t, "a1", r.URL.Query().Get("attempt_id"))
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, frames)
	}))
	defer server.Close()
	var out bytes.Buffer
	_, err := runCLI(context.Background(), []string{"execution", "stream", "--url", server.URL, "--id", "e1", "--cursor", "17", "--session-id", "s1", "--attempt-id", "a1", "--raw"}, &out, &bytes.Buffer{})
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	require.Equal(t, frames, out.String())
}

type notifyingWriter struct{ written chan struct{} }

func (w notifyingWriter) Write(p []byte) (int, error) {
	select {
	case w.written <- struct{}{}:
	default:
	}
	return len(p), nil
}

func TestStreamDeliversBeforeCloseAndHonorsCancellationWithoutOrdinaryTimeout(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		// Longer than the ordinary client timeout, to prove streaming disables it.
		select {
		case <-time.After(100 * time.Millisecond):
		case <-r.Context().Done():
			return
		}
		_, _ = io.WriteString(w, "id: 1\nevent: agent-output\ndata: {}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	client, err := newExecutionClient(server.URL, false)
	require.NoError(t, err)
	client.http.Timeout = 25 * time.Millisecond
	writer := notifyingWriter{written: make(chan struct{}, 1)}
	result := make(chan error, 1)
	go func() { result <- client.stream(ctx, "e1", &wire.StreamExecutionEventsParams{}, writer) }()
	select {
	case <-writer.written:
	case err := <-result:
		t.Fatalf("stream stopped before output: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("no incremental output")
	}
	cancel()
	select {
	case err := <-result:
		require.True(t, errors.Is(err, context.Canceled), err)
	case <-time.After(5 * time.Second):
		t.Fatal("stream did not stop")
	}
	require.Equal(t, 25*time.Millisecond, client.http.Timeout)
}

func TestStreamRejectsAPIAndContentTypeErrors(t *testing.T) {
	for _, tc := range []struct {
		status      int
		contentType string
		want        string
	}{
		{503, "application/json", "HTTP 503"},
		{200, "application/json", "expected text/event-stream"},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", tc.contentType)
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, `{"error":"unavailable"}`)
		}))
		client, err := newExecutionClient(server.URL, false)
		require.NoError(t, err)
		err = client.stream(context.Background(), "e1", &wire.StreamExecutionEventsParams{}, io.Discard)
		require.ErrorContains(t, err, tc.want)
		server.Close()
	}
}
