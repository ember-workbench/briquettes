// Package orchestration contains Temporal integration: the durable workflow,
// its activity policy, and the client used by ingress to start and query jobs.
package orchestration

import (
	"time"

	"example.com/software-factory/internal/factory"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

const (
	OrchestratorQueue = "factory-orchestrator"
	CoderQueue        = "factory-coder"
	ReviewerQueue     = "factory-reviewer"
	StatusQuery       = "status"

	// Keep these names stable: Temporal stores them in execution history.
	CoderActivity    = "Code"
	ReviewerActivity = "ReviewCandidate"
)

// Workflow defines the factory's state transitions. Temporal records the
// activity results; our code decides when to code, review, revise, or finish.
func Workflow(ctx workflow.Context, job factory.Job) (factory.Result, error) {
	progress := factory.Progress{Stage: "queued"}
	err := workflow.SetQueryHandler(ctx, StatusQuery, func() (factory.Progress, error) {
		return progress, nil
	})
	if err != nil {
		return factory.Result{}, err
	}

	result := factory.Result{Outcome: "changes_requested"}
	input := factory.CodeInput{Job: job}

	for round := 1; round <= job.MaxRounds; round++ {
		input.Round = round
		progress = factory.Progress{Stage: "coding", Round: round}

		candidate, err := codeCandidate(ctx, input)
		if err != nil {
			return factory.Result{}, err
		}

		progress.Stage = "reviewing"
		review, err := reviewCandidate(ctx, factory.ReviewInput{Job: job, Candidate: candidate})
		if err != nil {
			return factory.Result{}, err
		}

		result.Candidate = candidate
		result.History = append(result.History, factory.RoundResult{
			Candidate: candidate,
			Review:    review,
		})
		if review.Approved {
			result.Outcome = "approved"
			progress.Stage = "completed"
			return result, nil
		}

		input.Previous = &candidate
		input.Feedback = review.Feedback
	}

	progress.Stage = "completed"
	return result, nil
}

func codeCandidate(ctx workflow.Context, input factory.CodeInput) (factory.Candidate, error) {
	ctx = workflow.WithActivityOptions(ctx, activityPolicy(CoderQueue))
	var candidate factory.Candidate
	err := workflow.ExecuteActivity(ctx, CoderActivity, input).Get(ctx, &candidate)
	return candidate, err
}

func reviewCandidate(ctx workflow.Context, input factory.ReviewInput) (factory.Review, error) {
	ctx = workflow.WithActivityOptions(ctx, activityPolicy(ReviewerQueue))
	var review factory.Review
	err := workflow.ExecuteActivity(ctx, ReviewerActivity, input).Get(ctx, &review)
	return review, err
}

// Execution retries recover infrastructure failures. Rejected reviews advance
// the revision loop above instead of using this retry policy.
func activityPolicy(queue string) workflow.ActivityOptions {
	return workflow.ActivityOptions{
		TaskQueue:              queue,
		StartToCloseTimeout:    15 * time.Minute,
		ScheduleToCloseTimeout: 35 * time.Minute,
		HeartbeatTimeout:       30 * time.Second,
		WaitForCancellation:    true,
		RetryPolicy:            &temporal.RetryPolicy{MaximumAttempts: 2},
	}
}
