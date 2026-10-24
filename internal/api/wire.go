package api

import (
	"github.com/ember-workbench/briquettes/internal/execution"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

func fromWireRequest(input wire.JobRequest) Request {
	result := Request{RepositoryID: input.Repository, Workflow: input.Workflow}
	if input.JobId != nil {
		result.ID = *input.JobId
	}
	if input.Inputs != nil {
		result.Inputs = make(map[string]string, len(input.Inputs))
		for key, value := range input.Inputs {
			result.Inputs[key] = ""
			if value != nil {
				result.Inputs[key] = *value
			}
		}
	}
	return result
}

func toWireSubmission(input Submission) wire.Submission {
	return wire.Submission{JobId: input.JobID, StatusUrl: input.StatusURL}
}

func toWireStatus(input Status) wire.JobStatus {
	result := wire.JobStatus{JobId: input.ID, State: input.State}
	if input.Error != "" {
		result.Error = &input.Error
	}
	if input.ExecutionProgress != nil {
		p := input.ExecutionProgress
		result.ExecutionProgress = &wire.ExecutionProgress{Workflow: p.Workflow, Digest: p.Digest, Step: p.Step, Worker: p.Worker, Visit: p.Visit, Stage: wire.ExecutionProgressStage(p.Stage)}
	}
	if input.ExecutionResult != nil {
		r := toWireResult(*input.ExecutionResult)
		result.ExecutionResult = &r
	}
	return result
}

func toWireResult(input execution.Result) wire.ExecutionResult {
	result := wire.ExecutionResult{Outcome: input.Outcome}
	if input.History == nil {
		return result
	}
	history := make([]wire.VisitResult, len(input.History))
	for i, visit := range input.History {
		inv := visit.Invocation
		history[i] = wire.VisitResult{
			Invocation: wire.Invocation{JobId: inv.JobID, StepId: inv.StepID, Visit: inv.Visit, WorkerId: inv.WorkerID, WorkerRevision: inv.WorkerRevision, WorkflowDigest: inv.WorkflowDigest},
			Result:     wire.StepResult{Outcome: visit.Result.Outcome},
		}
		if visit.Result.Exports != nil {
			exports := visit.Result.Exports
			history[i].Result.Exports = &exports
		}
	}
	result.History = &history
	return result
}
