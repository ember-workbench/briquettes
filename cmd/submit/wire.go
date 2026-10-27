package main

import (
	factoryapi "github.com/ember-workbench/briquettes/internal/api"
	"github.com/ember-workbench/briquettes/internal/execution"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

func toWireRequest(input factoryapi.Request) wire.RunRequest {
	result := wire.RunRequest{Repository: input.RepositoryID, Workflow: input.Workflow}
	if input.ID != "" {
		result.RunId = &input.ID
	}
	if input.Inputs != nil {
		result.Inputs = make(map[string]*string, len(input.Inputs))
		for key, value := range input.Inputs {
			result.Inputs[key] = &value
		}
	}
	return result
}

func fromWireStatus(input wire.Run) factoryapi.Status {
	result := factoryapi.Status{ID: input.RunId, PlanID: input.PlanId, State: input.State}
	if input.Error != nil {
		result.Error = *input.Error
	}
	if p := input.ExecutionProgress; p != nil {
		result.ExecutionProgress = &execution.Progress{Workflow: p.Workflow, Digest: p.Digest, Step: p.Step, Worker: p.Worker, Visit: p.Visit, Stage: string(p.Stage)}
	}
	if r := input.ExecutionResult; r != nil {
		result.ExecutionResult = &execution.Result{Outcome: r.Outcome}
		if r.History != nil {
			history := make([]execution.VisitResult, len(*r.History))
			for i, visit := range *r.History {
				inv := visit.Invocation
				history[i] = execution.VisitResult{
					Invocation: execution.Invocation{RunID: inv.RunId, StepID: inv.StepId, Visit: inv.Visit, WorkerID: inv.WorkerId, WorkerRevision: inv.WorkerRevision, WorkflowDigest: inv.WorkflowDigest},
					Result:     execution.StepResult{Outcome: visit.Result.Outcome},
				}
				if visit.Result.Exports != nil {
					history[i].Result.Exports = *visit.Result.Exports
				}
			}
			result.ExecutionResult.History = history
		}
	}
	return result
}
