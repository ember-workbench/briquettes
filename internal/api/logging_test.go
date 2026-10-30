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

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/logging"
)

func TestRequestLogsCarryGeneratedRunIDBeforeConfigurationResolution(t *testing.T) {
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(logging.NewHandler(slog.NewJSONHandler(&output, nil))))
	t.Cleanup(func() { slog.SetDefault(previous) })
	executions, _ := configuredExecutions(t)
	handler := authenticatedTestHandler(executions, Config{})
	request := httptest.NewRequest(http.MethodPost, "/api/executions", strings.NewReader(`{"repository":"project","workflow":"triage","inputs":{}}`))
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
	executionID, ok := records[0]["execution_id"].(string)
	require.True(t, ok)
	require.NotEmpty(t, executionID)
	requestID := records[0]["request_id"]
	require.NotEmpty(t, requestID)
	for _, record := range records[:3] {
		require.Equal(t, executionID, record["execution_id"])
		require.Equal(t, requestID, record["request_id"])
		require.Equal(t, "triage", record["workflow"])
	}
	require.Equal(t, "resolving workflow", records[0]["msg"])
	require.Equal(t, float64(400), records[2]["status"])
	require.Equal(t, "POST", records[2]["method"])
	require.NotContains(t, records[3], "execution_id")
	require.NotEqual(t, requestID, records[3]["request_id"])
	require.Equal(t, float64(200), records[3]["status"])
}
