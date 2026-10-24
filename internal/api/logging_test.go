package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/stretchr/testify/require"
)

func TestRequestLogsCarryGeneratedJobIDBeforeConfigurationResolution(t *testing.T) {
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(logging.NewHandler(slog.NewJSONHandler(&output, nil))))
	t.Cleanup(func() { slog.SetDefault(previous) })
	jobs, _ := configuredJobs(t)
	handler := authenticatedTestHandler(jobs, Config{})
	request := httptest.NewRequest(http.MethodPost, "/api/jobs", strings.NewReader(`{"repository":"project","workflow":"triage","inputs":{}}`))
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
	require.Equal(t, "resolving workflow", records[0]["msg"])
	require.Equal(t, float64(400), records[2]["status"])
	require.Equal(t, "POST", records[2]["method"])
	require.NotContains(t, records[3], "job_id")
	require.NotEqual(t, requestID, records[3]["request_id"])
	require.Equal(t, float64(200), records[3]["status"])
}
