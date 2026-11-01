package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/artifact"
)

type cancelAfterWrite struct {
	http.ResponseWriter
	cancel context.CancelFunc
}

func (w cancelAfterWrite) Write(body []byte) (int, error) {
	n, err := w.ResponseWriter.Write(body)
	if err == nil {
		err = http.NewResponseController(w.ResponseWriter).Flush()
	}
	w.cancel()
	return n, err
}

func TestCanceledArtifactStreamAbortsConnection(t *testing.T) {
	store, err := artifact.New(t.TempDir())
	require.NoError(t, err)
	contents := strings.Repeat("artifact bytes\n", 20000)
	ref, err := store.Put(context.Background(), "job", "text/plain", strings.NewReader(contents))
	require.NoError(t, err)
	handler := authenticatedTestHandler(&restExecutions{}, Config{Artifacts: store})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		handler.ServeHTTP(cancelAfterWrite{ResponseWriter: w, cancel: cancel}, r.WithContext(ctx))
	}))
	defer server.Close()
	response, err := server.Client().Get(server.URL + "/api/executions/job/artifacts/" + ref.ID)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(response.Body.Close) // Best-effort cleanup.
	require.Equal(t, 200, response.StatusCode)
	body, err := io.ReadAll(response.Body)
	require.Error(t, err, "a partial artifact must not look like a completed response")
	require.Less(t, len(body), len(contents))
	require.NotContains(t, string(body), `"error"`)
}
