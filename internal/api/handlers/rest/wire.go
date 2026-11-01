package rest

import (
	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

func fromWireRequest(input wire.ExecutionRequest) executionapp.Request {
	result := executionapp.Request{RepositoryID: input.Repository, Workflow: input.Workflow}
	if input.ExecutionID != nil {
		result.ID = *input.ExecutionID
	}
	if input.Inputs != nil {
		result.Inputs = make(map[string]string, len(input.Inputs))
		for key, value := range input.Inputs {
			result.Inputs[key] = value
		}
	}
	return result
}

func toWireSubmission(input executionapp.Submission) wire.Submission {
	return wire.Submission{ExecutionID: input.ExecutionID, PlanID: input.PlanID, StatusURL: statusURL(input.ExecutionID)}
}

func toWireStatus(input executionmodel.Execution) wire.Execution {
	result := toWireRecordedExecution(input)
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

func toWireResult(input executionmodel.Result) wire.ExecutionResult {
	result := wire.ExecutionResult{Outcome: input.Outcome}
	if input.Visits == nil {
		return result
	}
	history := make([]wire.VisitResult, len(input.Visits))
	for i, visit := range input.Visits {
		inv := visit.Invocation
		history[i] = wire.VisitResult{
			Invocation: wire.Invocation{ExecutionID: inv.ExecutionID, StepID: inv.StepID, Visit: inv.Visit, WorkerID: inv.WorkerID, WorkerRevision: inv.WorkerRevision, WorkflowDigest: inv.WorkflowDigest},
			Result:     wire.StepResult{Outcome: visit.Result.Outcome},
		}
		if visit.Result.Exports != nil {
			exports := visit.Result.Exports
			history[i].Result.Exports = &exports
		}
	}
	result.Visits = &history
	return result
}

func statusURL(id string) string { return wire.ExecutionsPath + "/" + id }
