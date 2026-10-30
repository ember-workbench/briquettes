package rest

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

type fakeExecutions struct{ input executionapp.Request }

func (f *fakeExecutions) Submit(_ context.Context, r executionapp.Request) (executionapp.Submission, error) {
	f.input = r
	return executionapp.Submission{ExecutionID: "accepted"}, nil
}
func (*fakeExecutions) Status(context.Context, string) (executionmodel.Execution, error) {
	return executionmodel.Execution{}, nil
}
func (*fakeExecutions) Cancel(context.Context, string) error { return nil }
func (*fakeExecutions) Health(context.Context) error         { return nil }
func TestDirectRESTHandler(t *testing.T) {
	app := &fakeExecutions{}
	handler := NewHandler(app, Config{})
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/executions", strings.NewReader(`{"repository":"repo","workflow":"inspect","inputs":{"prompt":"hello"}}`))
	r.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(w, r)
	require.Equal(t, 202, w.Code, w.Body.String())
	require.JSONEq(t, `{"execution_id":"accepted","plan_id":"","status_url":"/api/executions/accepted"}`, w.Body.String())
	require.Equal(t, "hello", app.input.Inputs["prompt"])
}
