package workspaceflow

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

const (
	describeSuffix                 = "workspace-worker"
	maxSessionAttempts             = 3
	defaultSessionHeartbeatTimeout = 20 * time.Second
	sessionRecoveryDelay           = time.Second
	recoveryActivitySuffix         = "-recovery-"
)

type recoveryAttemptKey struct{}

// BusinessActivityID keeps recovered schedules distinct within the same graph visit.
func BusinessActivityID(ctx workflow.Context, id string) string {
	attempt, _ := ctx.Value(recoveryAttemptKey{}).(int)
	if attempt <= 1 {
		return id
	}
	return id + recoveryActivitySuffix + strconv.Itoa(attempt)
}

// ExecuteSession lets Temporal choose a business worker for exactly one step.
// The session remains open through collection, while manager activities use the
// independently owned context and their own queue. It never selects a worker itself.
func ExecuteSession(ctx workflow.Context, request Request, run func(workflow.Context, Target) (steps.Result, error)) (Result, error) {
	if request.WorkerQueue == "" || run == nil {
		return Result{}, fmt.Errorf("workspace step requires a business queue and callback")
	}
	if request.SessionOptions.HeartbeatTimeout <= 0 {
		request.SessionOptions.HeartbeatTimeout = defaultSessionHeartbeatTimeout
	}
	var result Result
	var err error
	for attempt := 1; attempt <= maxSessionAttempts; attempt++ {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		var lost bool
		result, err, lost = executeSessionAttempt(ctx, request, run, attempt)
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		if !lost {
			return result, err
		}
		if result.businessErr != nil && !sessionInterruption(result.businessErr) {
			return result, result.businessErr
		}
		// A durable copy already authorizes completion even if the old worker is
		// unavailable for cleanup. Never repeat completed business work in this case.
		if result.Saved.ExecutionID != "" {
			return result, result.businessErr
		}
		if attempt == maxSessionAttempts {
			break
		}
		workflow.GetLogger(ctx).Warn("Workspace session lost; restoring last successful copy", "session_attempt", attempt, "error", err)
		if waitErr := workflow.Sleep(ctx, sessionRecoveryDelay); waitErr != nil {
			return result, waitErr
		}
	}
	return result, err
}

func executeSessionAttempt(ctx workflow.Context, request Request, run func(workflow.Context, Target) (steps.Result, error), attempt int) (result Result, err error, lost bool) {
	if ctx.Err() != nil {
		return Result{}, ctx.Err(), false
	}
	// Cancelling business work must not cancel the native reservation before
	// collection finishes. While admission is pending, cancellation can still
	// abandon it because no workspace has been prepared yet.
	owner, closeOwner := workflow.NewDisconnectedContext(ctx)
	defer closeOwner()
	transfers, cancelTransfers := workflow.WithCancel(owner)
	defer cancelTransfers()
	setup, cancelSetup := workflow.WithCancel(transfers)
	defer cancelSetup()
	var cancelBusiness workflow.CancelFunc
	workflow.Go(owner, func(watch workflow.Context) {
		selector := workflow.NewSelector(watch)
		if ctx.Done() != nil {
			selector.AddReceive(ctx.Done(), func(workflow.ReceiveChannel, bool) {
				if cancelBusiness != nil {
					cancelSetup()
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
		return Result{}, err, false
	}
	defer func() {
		var failure *temporal.ApplicationError
		lost = workflow.GetSessionInfo(session).SessionState == workflow.SessionStateFailed || errors.Is(err, workflow.ErrSessionFailed) || (errors.As(err, &failure) && failure.Type() == WorkerUnavailableErrorType)
		workflow.CompleteSession(session)
	}()
	workflow.Go(owner, func(watch workflow.Context) {
		selector := workflow.NewSelector(watch)
		selector.AddReceive(session.Done(), func(workflow.ReceiveChannel, bool) {
			if workflow.GetSessionInfo(session).SessionState == workflow.SessionStateFailed {
				cancelSetup()
				cancelTransfers()
			}
		})
		selector.AddReceive(owner.Done(), func(workflow.ReceiveChannel, bool) {})
		selector.Select(watch)
	})
	business, cancel := workflow.WithCancel(session)
	business = workflow.WithValue(business, recoveryAttemptKey{}, attempt)
	request.ActivityID = BusinessActivityID(business, request.ActivityID)
	cancelBusiness = cancel
	defer cancel()
	if ctx.Err() != nil {
		cancelSetup()
		cancelBusiness()
	}
	options := request.ManagerOptions
	options.TaskQueue = request.WorkerQueue
	options.ActivityID = request.ActivityID + steps.ActivityIDSeparator + describeSuffix
	options.WaitForCancellation = true
	var target Target
	if err := workflow.ExecuteActivity(workflow.WithActivityOptions(business, options), DescribeActivity, DescribeInput{Invocation: request.Setup.Invocation}).Get(business, &target); err != nil {
		return Result{}, err, false
	}
	request.Setup.Target = target
	result, err = execute(transfers, setup, request, func(_ workflow.Context, prepared Target) (steps.Result, error) {
		if prepared != target {
			return steps.Result{}, fmt.Errorf("manager setup returned a different session worker")
		}
		output, businessErr := run(business, prepared)
		if workflow.GetSessionInfo(session).SessionState == workflow.SessionStateFailed && (businessErr == nil || sessionInterruption(businessErr)) {
			return output, workflow.ErrSessionFailed
		}
		return output, businessErr
	})
	// Transport/business heartbeats can fail before the session heartbeat.
	// Keep the reservation until that liveness decision is available; otherwise
	// losing both containers in a pod would fail the flow before recovery starts.
	var failure *temporal.ApplicationError
	permanent := errors.As(err, &failure) && failure.NonRetryable()
	if err != nil && ctx.Err() == nil && !permanent && (result.businessErr == nil || sessionInterruption(result.businessErr)) && workflow.GetSessionInfo(session).SessionState == workflow.SessionStateOpen {
		if _, waitErr := workflow.AwaitWithTimeout(ctx, request.SessionOptions.HeartbeatTimeout, func() bool {
			return workflow.GetSessionInfo(session).SessionState == workflow.SessionStateFailed
		}); waitErr != nil {
			err = waitErr
		}
	}
	return result, err, false
}

// Worker/session interruption may retry on a restored copy. An application
// failure or exhausted execution timeout remains the business activity's result.
func sessionInterruption(err error) bool {
	if errors.Is(err, workflow.ErrSessionFailed) || temporal.IsCanceledError(err) {
		return true
	}
	var timeout *temporal.TimeoutError
	return errors.As(err, &timeout) && timeout.TimeoutType() == enumspb.TIMEOUT_TYPE_HEARTBEAT
}
