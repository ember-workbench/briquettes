package rest

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	"github.com/ember-workbench/briquettes/internal/artifact"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

func TestRESTSubmissionValidation(t *testing.T) {
	const valid = `{"repository":"project","workflow":"triage","inputs":{"task_title":"inspect"}}`
	for _, tc := range []struct {
		name, body, contentType string
		want                    int
	}{
		{"json", valid, "application/json", 202},
		{"missing content type", valid, "", 202},
		{"text content type", valid, "text/plain", 202},
		{"unknown field", `{"repository":"project","workflow":"triage","inputs":{},"task_title":"legacy"}`, "application/json", 400},
		{"malformed", `{`, "application/json", 400},
		{"trailing value", valid + ` {}`, "application/json", 400},
		{"at limit", strings.Repeat(" ", 1048576-len(valid)) + valid, "application/json", 202},
		{"over limit", strings.Repeat(" ", 1048577-len(valid)) + valid, "application/json", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			executions := &restExecutions{}
			r := httptest.NewRequest(http.MethodPost, "/api/executions", strings.NewReader(tc.body))
			if tc.contentType != "" {
				r.Header.Set("Content-Type", tc.contentType)
			}
			w := httptest.NewRecorder()
			NewHandler(executions, Config{}).ServeHTTP(w, r)
			require.Equal(t, tc.want, w.Code, w.Body.String())
			require.Equal(t, "application/json", w.Header().Get("Content-Type"))
			if tc.want == 400 {
				var body map[string]string
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
				require.NotEmpty(t, body["error"])
				require.Empty(t, executions.input.Workflow)
			}
		})
	}
}

func TestRESTServiceAndErrors(t *testing.T) {
	for _, tc := range []struct {
		name, method, path string
		err                error
		want               int
	}{
		{"unknown get", "GET", "/missing", nil, 404},
		{"unknown post", "POST", "/missing", nil, 404},
		{"method", "POST", "/api/health", nil, 405},
		{"head", "HEAD", "/api/health", nil, 200},
		{"healthy", "GET", "/api/health", nil, 200},
		{"unhealthy", "GET", "/api/health", errors.New("offline"), 503},
		{"invalid job", "GET", "/api/executions/invalid", executionapp.ErrInvalidExecution, 400},
		{"missing job", "GET", "/api/executions/missing", executionapp.ErrExecutionNotFound, 404},
		{"failed status", "GET", "/api/executions/job", errors.New("offline"), 500},
		{"failed cancel", "POST", "/api/executions/job/cancel", errors.New("offline"), 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			NewHandler(&restExecutions{err: tc.err}, Config{}).ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
			require.Equal(t, tc.want, w.Code, w.Body.String())
		})
	}
}

func TestRESTArtifactContract(t *testing.T) {
	store, err := artifact.New(t.TempDir())
	require.NoError(t, err)
	const content = "\x00\xffbinary report\n"
	ref, err := store.Put(context.Background(), "job", "application/octet-stream", strings.NewReader(content))
	require.NoError(t, err)
	srv := httptest.NewServer(NewHandler(&restExecutions{}, Config{Artifacts: store}))
	defer srv.Close()
	client, err := wire.NewClient(srv.URL)
	require.NoError(t, err)
	response, err := client.DownloadArtifact(context.Background(), "job", ref.ID)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(response.Body.Close) // Best-effort cleanup.
	require.Equal(t, 200, response.StatusCode)
	require.Equal(t, "application/octet-stream", response.Header.Get("Content-Type"))
	require.Equal(t, "attachment; filename="+ref.ID, response.Header.Get("Content-Disposition"))
	data, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.Equal(t, content, string(data))
	for _, path := range []string{"/api/executions/other/artifacts/" + ref.ID, "/api/executions/job/artifacts/invalid", "/api/executions/invalid!/artifacts/" + ref.ID} {
		w := httptest.NewRecorder()
		NewHandler(&restExecutions{}, Config{Artifacts: store}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, 404, w.Code)
		require.Equal(t, "text/plain; charset=utf-8", w.Header().Get("Content-Type"))
		require.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
	}
}
