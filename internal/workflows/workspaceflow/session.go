package workspaceflow

import (
	"fmt"

	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

const describeSuffix = "workspace-worker"

// ExecuteSession lets Temporal choose a business worker for exactly one step.
// The session remains open through collection, while manager activities use the
// independently owned context and their own queue. It never selects a worker itself.
func ExecuteSession(ctx workflow.Context, request Request, run func(workflow.Context, Target) (steps.Result, error)) (Result, error) {
	if request.WorkerQueue == "" || run == nil {
		return Result{}, fmt.Errorf("workspace step requires a business queue and callback")
	}
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	// Cancelling business work must not cancel the native reservation before
	// collection finishes. While admission is pending, cancellation can still
	// abandon it because no workspace has been prepared yet.
	owner, closeOwner := workflow.NewDisconnectedContext(ctx)
	defer closeOwner()
	var cancelBusiness workflow.CancelFunc
	workflow.Go(owner, func(watch workflow.Context) {
		selector := workflow.NewSelector(watch)
		if ctx.Done() != nil {
			selector.AddReceive(ctx.Done(), func(workflow.ReceiveChannel, bool) {
				if cancelBusiness != nil {
					cancelBusiness()
				} else {
					closeOwner()
				}
			})
		}
		selector.AddReceive(owner.Done(), func(workflow.ReceiveChannel, bool) {})
		selector.Select(watch)
	})
	base := workflow.WithActivityOptions(owner, workflow.ActivityOptions{TaskQueue: request.WorkerQueue})
	session, err := workflow.CreateSession(base, &request.SessionOptions)
	if err != nil {
		return Result{}, err
	}
	defer workflow.CompleteSession(session)
	business, cancel := workflow.WithCancel(session)
	cancelBusiness = cancel
	defer cancel()
	if ctx.Err() != nil {
		cancelBusiness()
	}
	options := request.ManagerOptions
	options.TaskQueue = request.WorkerQueue
	options.ActivityID = request.ActivityID + steps.ActivityIDSeparator + describeSuffix
	options.WaitForCancellation = true
	var target Target
	if err := workflow.ExecuteActivity(workflow.WithActivityOptions(business, options), DescribeActivity, DescribeInput{Invocation: request.Setup.Invocation}).Get(business, &target); err != nil {
		return Result{}, err
	}
	request.Setup.Target = target
	return Execute(owner, request, func(_ workflow.Context, prepared Target) (steps.Result, error) {
		if prepared != target {
			return steps.Result{}, fmt.Errorf("manager setup returned a different session worker")
		}
		return run(business, prepared)
	})
}
