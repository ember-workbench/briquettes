package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/conversations"
)

type failedObservationProvider struct{ conversationProvider }

func (failedObservationProvider) Observe(context.Context, string, string, func(conversations.Event) error) error {
	return errors.New("subscription transport failed")
}

func TestObservationFailureRetainsDiagnostic(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	items := &fakeService{}
	h, err := New(items, http.NotFoundHandler(), Options{Conversations: &conversations.Service{Provider: failedObservationProvider{}, Items: items}})
	require.NoError(t, err)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/conversations/foreman-1/messages/task-1/events", nil))
	require.Contains(t, w.Body.String(), "event: stream-error")
	require.NotContains(t, w.Body.String(), "subscription transport failed")
	var record map[string]any
	require.NoError(t, json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &record), "one diagnostic record expected")
	require.Equal(t, "subscription transport failed", record["error"])
	require.Equal(t, "foreman-1", record["conversation_id"])
	require.Equal(t, "task-1", record["message_id"])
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
	items := &fakeService{}
	h, err := New(items, http.NotFoundHandler(), Options{Conversations: &conversations.Service{Provider: conversationProvider{}, Items: items}})
	require.NoError(t, err)
	w := &failingStreamWriter{ResponseRecorder: httptest.NewRecorder()}
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/conversations/foreman-1/messages/task-1/events", nil))
	require.Equal(t, 2, w.writes, "no JSON write after the failed stream write")
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "text/event-stream", w.Header().Get("Content-Type"))
	require.NotContains(t, w.Body.String(), `"code":"unavailable"`)
}
