package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/a2aproject/a2a-go/a2a"
	"github.com/stretchr/testify/require"
	enumspb "go.temporal.io/api/enums/v1"

	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	"github.com/ember-workbench/briquettes/internal/artifact"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

func TestTransportInputParity(t *testing.T) {
	executions, capture := configuredExecutions(t)
	job := configuredJob("http-job", "software-change", configuredInputs())
	body, _ := json.Marshal(job)
	request := httptest.NewRequest(http.MethodPost, "/api/executions", bytes.NewReader(body))
	response := httptest.NewRecorder()
	authenticatedTestHandler(executions, Config{}).ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatal(response.Code, response.Body.String())
	}
	message := a2a.NewMessage(a2a.MessageRoleUser, a2a.TextPart{Text: "ignored because task input exists"})
	message.ID = "a2a-message"
	response = sendA2A(t, authenticatedTestHandler(executions, Config{}), &a2a.MessageSendParams{Message: message, Metadata: map[string]any{"factory": map[string]any{"repository": "project", "workflow": "software-change", "inputs": configuredInputs()}}})
	require.NotContains(t, response.Body.String(), `"error"`)
	var second executionmodel.Snapshot
	for id, snapshot := range capture.executions {
		if id != "http-job" {
			second = snapshot
		}
	}
	a, b := capture.executions["http-job"], second
	require.Equal(t, "feature/task", a.Inputs["working_branch"])
	require.Equal(t, a.Request, b.Request)
	if !reflect.DeepEqual(a.Inputs, b.Inputs) {
		t.Fatalf("HTTP %v A2A %v", a.Inputs, b.Inputs)
	}
	if capture.options.WorkflowIDReusePolicy != enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE || capture.options.RetryPolicy != nil {
		t.Fatal("changed execution retry/deduplication policy")
	}
}

func TestDurableArtifactDownload(t *testing.T) {
	executions, _ := configuredExecutions(t)
	store, _ := artifact.New(t.TempDir())
	ref, err := store.Put(context.Background(), "job", "text/plain", strings.NewReader("durable report"))
	if err != nil {
		t.Fatal(err)
	}
	handler := authenticatedTestHandler(executions, Config{Artifacts: store})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/executions/job/artifacts/"+ref.ID, nil))
	if response.Code != 200 || response.Body.String() != "durable report" {
		t.Fatal(response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/executions/other/artifacts/"+ref.ID, nil))
	if response.Code != 404 {
		t.Fatal("cross-job download", response.Code)
	}
}

func TestHTTPRejectsRemovedPoCFields(t *testing.T) {
	for _, field := range []string{`"task_title":"fix"`, `"max_rounds":2`, `"repository":"https://github.com/a/b.git"`, `"base_branch":"main"`, `"working_branch":"feature"`} {
		executions, _ := configuredExecutions(t)
		inputs, _ := json.Marshal(configuredInputs())
		body := fmt.Sprintf(`{"run_id":"job","inputs":%s,%s}`, inputs, field)
		response := httptest.NewRecorder()
		authenticatedTestHandler(executions, Config{}).ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/executions", strings.NewReader(body)))
		if response.Code != http.StatusBadRequest {
			t.Errorf("removed PoC field accepted: %s, %d", field, response.Code)
		}
	}
}

func TestA2ATextDoesNotSupplyDeclaredTask(t *testing.T) {
	executions, _ := configuredExecutions(t)
	message := a2a.NewMessage(a2a.MessageRoleUser, a2a.TextPart{Text: "must not become task"})
	message.ID = "missing-task"
	response := sendA2A(t, authenticatedTestHandler(executions, Config{}), &a2a.MessageSendParams{Message: message, Metadata: map[string]any{"factory": map[string]any{"repository": "project", "workflow": "software-change", "inputs": map[string]string{}}}})
	require.Contains(t, response.Body.String(), `"error"`)
	require.Contains(t, response.Body.String(), `"code":-32602`)

}

func TestSoftwareWorkflowRequiresBranchInput(t *testing.T) {
	for _, branch := range []string{"feature/task", "", "--bad"} {
		executions, _ := configuredExecutions(t)
		inputs := configuredInputs()
		inputs["working_branch"] = branch
		data, _ := json.Marshal(executionapp.Request{RepositoryID: "project", ID: "branch-test", Workflow: "software-change", Inputs: inputs})
		response := httptest.NewRecorder()
		authenticatedTestHandler(executions, Config{}).ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/executions", bytes.NewReader(data)))
		if branch == "feature/task" {
			require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
		} else {
			require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
		}
	}
}

func sendA2A(t *testing.T, handler http.Handler, params *a2a.MessageSendParams) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "message/send", "params": params})
	require.NoError(t, err)
	request := httptest.NewRequest(http.MethodPost, "/api/a2a", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	return response
}
