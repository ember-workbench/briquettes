package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/execution"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
	"github.com/stretchr/testify/require"
)

type restRuns struct {
	input  Request
	status Status
	err    error
}

func (j *restRuns) Submit(_ context.Context, input Request) (Submission, error) {
	j.input = input
	return Submission{RunID: "job", StatusURL: "/api/runs/job"}, j.err
}
func (j *restRuns) Status(context.Context, string) (Status, error) { return j.status, j.err }
func (j *restRuns) Cancel(context.Context, string) error           { return j.err }
func (j *restRuns) Health(context.Context) error                   { return j.err }

func TestGeneratedRESTAdapterRoundTrip(t *testing.T) {
	runs := &restRuns{status: Status{ID: "job", State: "completed", ExecutionResult: &execution.Result{
		Outcome: "reported", History: []execution.VisitResult{{Invocation: execution.Invocation{RunID: "job", StepID: "investigate", Visit: 1},
			Result: execution.StepResult{Outcome: "reported", Exports: map[string]json.RawMessage{"report": json.RawMessage(`{"number":9007199254740993}`)}}}},
	}}}
	server := httptest.NewServer(authenticatedTestHandler(runs, Config{}))
	defer server.Close()
	client, err := wire.NewClientWithResponses(server.URL)
	require.NoError(t, err)
	submission, err := client.SubmitRunWithResponse(context.Background(), wire.RunRequest{Repository: "project", Workflow: "triage", Inputs: map[string]*string{"task_title": nil}})
	require.NoError(t, err)
	require.Equal(t, 202, submission.StatusCode())
	require.Equal(t, "job", submission.JSON202.RunId)
	require.Equal(t, "/api/runs/job", submission.JSON202.StatusUrl)
	require.Equal(t, map[string]string{"task_title": ""}, runs.input.Inputs)
	status, err := client.GetRunWithResponse(context.Background(), "job")
	require.NoError(t, err)
	require.Equal(t, 200, status.StatusCode())
	require.Contains(t, string(status.Body), "9007199254740993")
	require.Equal(t, "reported", status.JSON200.ExecutionResult.Outcome)
	result, err := client.CancelRunWithResponse(context.Background(), "job")
	require.NoError(t, err)
	require.Equal(t, 202, result.StatusCode())
	require.True(t, result.JSON202.CancelRequested)
}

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
			runs := &restRuns{}
			r := httptest.NewRequest(http.MethodPost, "/api/runs", strings.NewReader(tc.body))
			if tc.contentType != "" {
				r.Header.Set("Content-Type", tc.contentType)
			}
			w := httptest.NewRecorder()
			authenticatedTestHandler(runs, Config{}).ServeHTTP(w, r)
			require.Equal(t, tc.want, w.Code, w.Body.String())
			require.Equal(t, "application/json", w.Header().Get("Content-Type"))
			if tc.want == 400 {
				var body map[string]string
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
				require.NotEmpty(t, body["error"])
				require.Empty(t, runs.input.Workflow)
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
		{"root", "GET", "/", nil, 200},
		{"unknown get", "GET", "/missing", nil, 404},
		{"unknown post", "POST", "/missing", nil, 404},
		{"method", "POST", "/api/health", nil, 405},
		{"head", "HEAD", "/api/health", nil, 200},
		{"healthy", "GET", "/api/health", nil, 200},
		{"unhealthy", "GET", "/api/health", errors.New("offline"), 503},
		{"invalid job", "GET", "/api/runs/invalid", ErrInvalidRun, 400},
		{"missing job", "GET", "/api/runs/missing", ErrRunNotFound, 404},
		{"failed status", "GET", "/api/runs/job", errors.New("offline"), 500},
		{"failed cancel", "POST", "/api/runs/job/cancel", errors.New("offline"), 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			authenticatedTestHandler(&restRuns{err: tc.err}, Config{}).ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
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
	srv := httptest.NewServer(authenticatedTestHandler(&restRuns{}, Config{Artifacts: store}))
	defer srv.Close()
	client, err := wire.NewClient(srv.URL)
	require.NoError(t, err)
	response, err := client.DownloadArtifact(context.Background(), "job", ref.ID)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, 200, response.StatusCode)
	require.Equal(t, "application/octet-stream", response.Header.Get("Content-Type"))
	require.Equal(t, "attachment; filename="+ref.ID, response.Header.Get("Content-Disposition"))
	data, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.Equal(t, content, string(data))
	for _, path := range []string{"/api/runs/other/artifacts/" + ref.ID, "/api/runs/job/artifacts/invalid", "/api/runs/invalid!/artifacts/" + ref.ID} {
		w := httptest.NewRecorder()
		authenticatedTestHandler(&restRuns{}, Config{Artifacts: store}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, 404, w.Code)
		require.Equal(t, "text/plain; charset=utf-8", w.Header().Get("Content-Type"))
		require.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
	}
}
