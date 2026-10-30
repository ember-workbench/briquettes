package rest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/stretchr/testify/require"

	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

func assertRESTResponse(t *testing.T, request *http.Request, response *httptest.ResponseRecorder) {
	t.Helper()
	spec, err := wire.GetSpec()
	require.NoError(t, err)
	spec.Servers = nil
	router, err := gorillamux.NewRouter(spec)
	require.NoError(t, err)
	route, params, err := router.FindRoute(request)
	require.NoError(t, err)
	input := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: request, PathParams: params, Route: route},
		Status:                 response.Code, Header: response.Header(),
	}
	input.SetBodyBytes(response.Body.Bytes())
	require.NoError(t, openapi3filter.ValidateResponse(request.Context(), input))
}

func TestRESTResponseConformance(t *testing.T) {
	for _, tc := range []struct {
		method, path, body string
		failure            error
	}{
		{"GET", "/api/service-info", "", nil},
		{"GET", "/api/health", "", nil},
		{"GET", "/api/health", "", executionapp.ErrExecutionNotFound},
		{"POST", "/api/executions", `{"repository":"project","workflow":"triage","inputs":{}}`, nil},
		{"POST", "/api/executions", `{"repository":"project","workflow":"triage","inputs":{}}`, executionapp.ErrInvalidExecution},
		{"POST", "/api/executions", `{"repository":"project","workflow":"triage","inputs":{}}`, context.DeadlineExceeded},
		{"GET", "/api/executions/job", "", nil},
		{"GET", "/api/executions/job", "", executionapp.ErrInvalidExecution},
		{"GET", "/api/executions/job", "", executionapp.ErrExecutionNotFound},
		{"GET", "/api/executions/job", "", context.DeadlineExceeded},
		{"POST", "/api/executions/job/cancel", "", nil},
		{"POST", "/api/executions/job/cancel", "", executionapp.ErrInvalidExecution},
		{"POST", "/api/executions/job/cancel", "", executionapp.ErrExecutionNotFound},
		{"POST", "/api/executions/job/cancel", "", context.DeadlineExceeded},
	} {
		t.Run(tc.method+" "+tc.path+" "+errorName(tc.failure), func(t *testing.T) {
			request := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			response := httptest.NewRecorder()
			NewHandler(&restExecutions{err: tc.failure}, Config{}).ServeHTTP(response, request)
			assertRESTResponse(t, request, response)
		})
	}
}

func errorName(err error) string {
	if err == nil {
		return "success"
	}
	return err.Error()
}

func TestRESTStatusCollections(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status executionmodel.Execution
		want   string
	}{
		{"nil history", executionmodel.Execution{ID: "job", State: "completed", ExecutionResult: &executionmodel.Result{Outcome: "done"}}, `{"execution_id":"job","plan_id":"","state":"completed","execution_result":{"outcome":"done","visits":null}}`},
		{"empty history", executionmodel.Execution{ID: "job", State: "completed", ExecutionResult: &executionmodel.Result{Outcome: "done", Visits: []stepcontract.VisitResult{}}}, `{"execution_id":"job","plan_id":"","state":"completed","execution_result":{"outcome":"done","visits":[]}}`},
		{"running", executionmodel.Execution{ID: "job", State: "running", ExecutionProgress: &executionmodel.Progress{Stage: "queued"}}, `{"execution_id":"job","plan_id":"","state":"running","execution_progress":{"workflow":"","digest":"","step":"","worker":"","visit":0,"stage":"queued"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/api/executions/job", nil)
			response := httptest.NewRecorder()
			NewHandler(&restExecutions{status: tc.status}, Config{}).ServeHTTP(response, request)
			require.JSONEq(t, tc.want, response.Body.String())
			assertRESTResponse(t, request, response)
		})
	}
}

type deadlineJobs struct {
	restExecutions
	deadline time.Time
}

func (j *deadlineJobs) Health(ctx context.Context) error {
	j.deadline, _ = ctx.Deadline()
	return nil
}

func TestRESTHealthDeadline(t *testing.T) {
	executions := &deadlineJobs{}
	w := httptest.NewRecorder()
	NewHandler(executions, Config{}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	require.Equal(t, 200, w.Code)
	require.InDelta(t, 3.0, time.Until(executions.deadline).Seconds(), 0.25)
}
