package rest

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSubmissionRejectsNullInputValues(t *testing.T) {
	executions := &restExecutions{}
	response := httptest.NewRecorder()
	NewHandler(executions, Config{}).ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/executions", strings.NewReader(`{"repository":"project","workflow":"triage","inputs":{"task_title":null}}`)))
	require.Equal(t, http.StatusBadRequest, response.Code)
	require.Empty(t, executions.input.RepositoryID)
}
