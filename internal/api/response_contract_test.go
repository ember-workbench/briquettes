package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/ember-workbench/briquettes/internal/execution"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
	"github.com/stretchr/testify/require"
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
		{"GET", "/api/health", "", ErrRunNotFound},
		{"POST", "/api/runs", `{"repository":"project","workflow":"triage","inputs":{}}`, nil},
		{"POST", "/api/runs", `{"repository":"project","workflow":"triage","inputs":{}}`, ErrInvalidRun},
		{"POST", "/api/runs", `{"repository":"project","workflow":"triage","inputs":{}}`, context.DeadlineExceeded},
		{"GET", "/api/runs/job", "", nil},
		{"GET", "/api/runs/job", "", ErrInvalidRun},
		{"GET", "/api/runs/job", "", ErrRunNotFound},
		{"GET", "/api/runs/job", "", context.DeadlineExceeded},
		{"POST", "/api/runs/job/cancel", "", nil},
		{"POST", "/api/runs/job/cancel", "", ErrInvalidRun},
		{"POST", "/api/runs/job/cancel", "", ErrRunNotFound},
		{"POST", "/api/runs/job/cancel", "", context.DeadlineExceeded},
	} {
		t.Run(tc.method+" "+tc.path+" "+errorName(tc.failure), func(t *testing.T) {
			request := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			response := httptest.NewRecorder()
			authenticatedTestHandler(&restRuns{err: tc.failure}, Config{}).ServeHTTP(response, request)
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
		status Status
		want   string
	}{
		{"nil history", Status{ID: "job", State: "completed", ExecutionResult: &execution.Result{Outcome: "done"}}, `{"run_id":"job","plan_id":"","state":"completed","execution_result":{"outcome":"done","history":null}}`},
		{"empty history", Status{ID: "job", State: "completed", ExecutionResult: &execution.Result{Outcome: "done", History: []execution.VisitResult{}}}, `{"run_id":"job","plan_id":"","state":"completed","execution_result":{"outcome":"done","history":[]}}`},
		{"running", Status{ID: "job", State: "running", ExecutionProgress: &execution.Progress{Stage: "queued"}}, `{"run_id":"job","plan_id":"","state":"running","execution_progress":{"workflow":"","digest":"","step":"","worker":"","visit":0,"stage":"queued"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/api/runs/job", nil)
			response := httptest.NewRecorder()
			authenticatedTestHandler(&restRuns{status: tc.status}, Config{}).ServeHTTP(response, request)
			require.JSONEq(t, tc.want, response.Body.String())
			assertRESTResponse(t, request, response)
		})
	}
}

type deadlineJobs struct {
	restRuns
	deadline time.Time
}

func (j *deadlineJobs) Health(ctx context.Context) error {
	j.deadline, _ = ctx.Deadline()
	return nil
}

func TestRESTHealthDeadline(t *testing.T) {
	runs := &deadlineJobs{}
	w := httptest.NewRecorder()
	authenticatedTestHandler(runs, Config{}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	require.Equal(t, 200, w.Code)
	require.InDelta(t, 3.0, time.Until(runs.deadline).Seconds(), 0.25)
}
