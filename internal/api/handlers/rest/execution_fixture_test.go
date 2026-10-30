package rest

import (
	"context"

	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

type restExecutions struct {
	input  executionapp.Request
	status executionmodel.Execution
	err    error
}

func (j *restExecutions) Submit(_ context.Context, input executionapp.Request) (executionapp.Submission, error) {
	j.input = input
	return executionapp.Submission{ExecutionID: "job"}, j.err
}
func (j *restExecutions) Status(context.Context, string) (executionmodel.Execution, error) {
	return j.status, j.err
}
func (j *restExecutions) Cancel(context.Context, string) error { return j.err }
func (j *restExecutions) Health(context.Context) error         { return j.err }
