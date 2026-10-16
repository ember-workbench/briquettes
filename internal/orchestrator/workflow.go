// Package orchestrator owns the durable code → review → revise decision loop.
// It schedules activities by name and never imports their implementations.
package orchestrator

import (
	"time"

	"example.com/software-factory/internal/contracts"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

// Workflow defines the factory's state transitions. Temporal records the
// activity results; our code decides when to code, review, revise, or finish.
func Workflow(ctx workflow.Context, job contracts.Job) (contracts.Result, error) {
	progress := contracts.Progress{Stage: "queued"}
	err := workflow.SetQueryHandler(ctx, contracts.StatusQuery, func() (contracts.Progress, error) {
		return progress, nil
	})
	if err != nil {
		return contracts.Result{}, err
	}

	result := contracts.Result{Outcome: "changes_requested"}
	input := contracts.CodeInput{Job: job}

	for round := 1; round <= job.MaxRounds; round++ {
		input.Round = round
		progress = contracts.Progress{Stage: "coding", Round: round}

		// Our decision: ask the coder for a candidate. Temporal delivers the
		// activity to its worker and records the returned result for replay.
		coderCtx := workflow.WithActivityOptions(ctx, activityPolicy(contracts.CoderQueue))
		var candidate contracts.Candidate
		err := workflow.ExecuteActivity(coderCtx, contracts.CoderActivity, input).Get(ctx, &candidate)
		if err != nil {
			return contracts.Result{}, err
		}

		progress.Stage = "reviewing"
		// Review is a separate durable activity. A reviewer failure does not
		// require rerunning a coding activity whose completion was recorded.
		reviewerCtx := workflow.WithActivityOptions(ctx, activityPolicy(contracts.ReviewerQueue))
		var review contracts.Review
		err = workflow.ExecuteActivity(reviewerCtx, contracts.ReviewerActivity, contracts.ReviewInput{
			Job:       job,
			Candidate: candidate,
		}).Get(ctx, &review)
		if err != nil {
			return contracts.Result{}, err
		}

		result.Candidate = candidate
		result.History = append(result.History, contracts.RoundResult{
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

// Temporal retries failed activities, at most twice here. A rejected review
// advances the revision loop instead. Without heartbeats, a lost worker is
// detected when the 15-minute activity timeout expires.
func activityPolicy(queue string) workflow.ActivityOptions {
	return workflow.ActivityOptions{
		TaskQueue:           queue,
		StartToCloseTimeout: 15 * time.Minute,
		RetryPolicy:         &temporal.RetryPolicy{MaximumAttempts: 2},
	}
}
