package main

import (
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

func toWireRequest(input submitRequest) wire.ExecutionRequest {
	result := wire.ExecutionRequest{Repository: input.RepositoryID, Workflow: input.Workflow}
	if input.ID != "" {
		result.ExecutionID = &input.ID
	}
	if input.Inputs != nil {
		result.Inputs = make(map[string]string, len(input.Inputs))
		for key, value := range input.Inputs {
			result.Inputs[key] = value
		}
	}
	return result
}

func fromWireStatus(input wire.Execution) executionmodel.Execution {
	result := executionmodel.Execution{ID: input.ExecutionID, PlanID: input.PlanID, State: input.State}
	if input.Error != nil {
		result.Error = *input.Error
	}
	if p := input.ExecutionProgress; p != nil {
		result.ExecutionProgress = &executionmodel.Progress{Workflow: p.Workflow, Digest: p.Digest, Step: p.Step, Worker: p.Worker, Visit: p.Visit, Stage: string(p.Stage)}
	}
	if r := input.ExecutionResult; r != nil {
		result.ExecutionResult = &executionmodel.Result{Outcome: r.Outcome}
		if r.Visits != nil {
			history := make([]stepcontract.VisitResult, len(*r.Visits))
			for i, visit := range *r.Visits {
				inv := visit.Invocation
				history[i] = stepcontract.VisitResult{
					Invocation: stepcontract.Invocation{ExecutionID: inv.ExecutionID, StepID: inv.StepID, Visit: inv.Visit, WorkerID: inv.WorkerID, WorkerRevision: inv.WorkerRevision, WorkflowDigest: inv.WorkflowDigest},
					Result:     stepcontract.Result{Outcome: visit.Result.Outcome},
				}
				if visit.Result.Exports != nil {
					history[i].Result.Exports = *visit.Result.Exports
				}
			}
			result.ExecutionResult.Visits = history
		}
	}
	return result
}
