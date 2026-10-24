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
		{"GET", "/api/health", "", ErrJobNotFound},
		{"POST", "/api/jobs", `{"repository":"project","workflow":"triage","inputs":{}}`, nil},
		{"POST", "/api/jobs", `{"repository":"project","workflow":"triage","inputs":{}}`, ErrInvalidJob},
		{"POST", "/api/jobs", `{"repository":"project","workflow":"triage","inputs":{}}`, context.DeadlineExceeded},
		{"GET", "/api/jobs/job", "", nil},
		{"GET", "/api/jobs/job", "", ErrInvalidJob},
		{"GET", "/api/jobs/job", "", ErrJobNotFound},
		{"GET", "/api/jobs/job", "", context.DeadlineExceeded},
		{"POST", "/api/jobs/job/cancel", "", nil},
		{"POST", "/api/jobs/job/cancel", "", ErrInvalidJob},
		{"POST", "/api/jobs/job/cancel", "", ErrJobNotFound},
		{"POST", "/api/jobs/job/cancel", "", context.DeadlineExceeded},
	} {
		t.Run(tc.method+" "+tc.path+" "+errorName(tc.failure), func(t *testing.T) {
			request := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			response := httptest.NewRecorder()
			authenticatedTestHandler(&restJobs{err: tc.failure}, Config{}).ServeHTTP(response, request)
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
		{"nil history", Status{ID: "job", State: "completed", ExecutionResult: &execution.Result{Outcome: "done"}}, `{"job_id":"job","state":"completed","execution_result":{"outcome":"done","history":null}}`},
		{"empty history", Status{ID: "job", State: "completed", ExecutionResult: &execution.Result{Outcome: "done", History: []execution.VisitResult{}}}, `{"job_id":"job","state":"completed","execution_result":{"outcome":"done","history":[]}}`},
		{"running", Status{ID: "job", State: "running", ExecutionProgress: &execution.Progress{Stage: "queued"}}, `{"job_id":"job","state":"running","execution_progress":{"workflow":"","digest":"","step":"","worker":"","visit":0,"stage":"queued"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/api/jobs/job", nil)
			response := httptest.NewRecorder()
			authenticatedTestHandler(&restJobs{status: tc.status}, Config{}).ServeHTTP(response, request)
			require.JSONEq(t, tc.want, response.Body.String())
			assertRESTResponse(t, request, response)
		})
	}
}

type deadlineJobs struct {
	restJobs
	deadline time.Time
}

func (j *deadlineJobs) Health(ctx context.Context) error {
	j.deadline, _ = ctx.Deadline()
	return nil
}

func TestRESTHealthDeadline(t *testing.T) {
	jobs := &deadlineJobs{}
	w := httptest.NewRecorder()
	authenticatedTestHandler(jobs, Config{}).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	require.Equal(t, 200, w.Code)
	require.InDelta(t, 3.0, time.Until(jobs.deadline).Seconds(), 0.25)
}
