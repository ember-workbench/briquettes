package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/repositoryworkflow"
	"github.com/stretchr/testify/require"
)

type failingLogLoader struct{}

func (failingLogLoader) Load(ctx context.Context, _, _, _ string) (repositoryworkflow.Loaded, error) {
	slog.InfoContext(ctx, "loading workflow")
	return repositoryworkflow.Loaded{}, repositoryworkflow.ErrInvalidSource
}

func TestRequestLogsCarryGeneratedJobIDBeforeRepositoryIO(t *testing.T) {
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(logging.NewHandler(slog.NewJSONHandler(&output, nil))))
	t.Cleanup(func() { slog.SetDefault(previous) })
	jobs := &TemporalJobs{Loader: failingLogLoader{}}
	handler := authenticatedTestHandler(jobs, Config{})
	request := httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(`{"workflow":"triage","inputs":{"repository":"https://github.com/example/project.git","base_branch":"main"}}`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	require.Equal(t, 400, response.Code)
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	decoder := json.NewDecoder(&output)
	var records []map[string]any
	for {
		var record map[string]any
		err := decoder.Decode(&record)
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		records = append(records, record)
	}
	require.Len(t, records, 4)
	jobID, ok := records[0]["job_id"].(string)
	require.True(t, ok)
	require.NotEmpty(t, jobID)
	requestID := records[0]["request_id"]
	require.NotEmpty(t, requestID)
	for _, record := range records[:3] {
		require.Equal(t, jobID, record["job_id"])
		require.Equal(t, requestID, record["request_id"])
		require.Equal(t, "triage", record["workflow"])
	}
	require.Equal(t, "loading workflow", records[0]["msg"])
	require.Equal(t, float64(400), records[2]["status"])
	require.Equal(t, "POST", records[2]["method"])
	require.NotContains(t, records[3], "job_id")
	require.NotEqual(t, requestID, records[3]["request_id"])
	require.Equal(t, float64(200), records[3]["status"])
}
