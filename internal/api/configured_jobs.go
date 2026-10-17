package api

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	"example.com/software-factory/internal/contracts"
	"example.com/software-factory/internal/definition"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
)

func (jobs *TemporalJobs) submitConfigured(ctx context.Context, job contracts.Job) (contracts.Submission, error) {
	execution, err := jobs.prepareConfigured(job)
	if err != nil {
		return contracts.Submission{}, fmt.Errorf("%w: %v", contracts.ErrInvalidJob, err)
	}
	deadline := jobs.ExecutionTimeout
	if deadline == 0 {
		deadline = 24 * time.Hour
	}
	_, err = jobs.Client.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: execution.JobID, TaskQueue: contracts.OrchestratorQueue, WorkflowIDReusePolicy: enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE, WorkflowExecutionErrorWhenAlreadyStarted: true, WorkflowExecutionTimeout: deadline}, contracts.ConfiguredWorkflowName, execution)
	var duplicate *serviceerror.WorkflowExecutionAlreadyStarted
	if err != nil && !errors.As(err, &duplicate) {
		return contracts.Submission{}, err
	}
	return contracts.Submission{JobID: execution.JobID, StatusURL: "/jobs/" + execution.JobID}, nil
}

func (jobs *TemporalJobs) prepareConfigured(job contracts.Job) (contracts.Execution, error) {
	var empty contracts.Execution
	var err error
	if job.ID == "" {
		job.ID, err = contracts.NewJobID()
		if err != nil {
			return empty, err
		}
	}
	name := job.Workflow
	if name == "" {
		name = jobs.DefaultWorkflow
	}
	if name == "" {
		return empty, fmt.Errorf("no default workflow configured")
	}
	declared, ok := jobs.Catalog.Workflow(name)
	if !ok {
		return empty, fmt.Errorf("unknown workflow %q", name)
	}
	inputs := maps.Clone(job.Inputs)
	if inputs == nil {
		inputs = map[string]string{}
	}
	if job.Task != "" {
		if name != jobs.DefaultWorkflow {
			return empty, fmt.Errorf("legacy task is only supported for the default workflow")
		}
		if task, ok := inputs["task"]; ok && task != job.Task {
			return empty, fmt.Errorf("conflicting task fields")
		}
		inputs["task"] = job.Task
	}
	if _, hasTask := declared.Inputs["task"]; hasTask {
		if _, exists := inputs["task"]; !exists {
			if job.MessageText != "" {
				inputs["task"] = job.MessageText
			} else if job.Workflow == "" && len(job.Inputs) == 0 {
				inputs["task"] = contracts.DefaultTask
			}
		}
	}
	execution, err := jobs.Catalog.Resolve(job.ID, name, inputs)
	if err != nil {
		return empty, err
	}
	if job.MaxRounds != 0 {
		if name != jobs.DefaultWorkflow || job.MaxRounds < 1 {
			return empty, fmt.Errorf("invalid legacy revision bound")
		}
		changed := false
		for i, step := range execution.Definition.Steps {
			policy := contracts.EffectivePolicy(execution.Definition.Defaults, step.StepPolicy)
			if policy.MaxVisits <= 1 {
				continue
			}
			if job.MaxRounds > policy.MaxVisits {
				return empty, fmt.Errorf("max_rounds exceeds workflow bound")
			}
			execution.Definition.Steps[i].MaxVisits = job.MaxRounds
			changed = true
		}
		if !changed {
			return empty, fmt.Errorf("workflow has no configurable revision loop")
		}
		return definition.Freeze(execution)
	}
	return execution, nil
}

func (jobs *TemporalJobs) configuredProgress(ctx context.Context, id string) *contracts.ExecutionProgress {
	progress := &contracts.ExecutionProgress{Stage: "queued"}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	value, err := jobs.Client.QueryWorkflow(ctx, id, "", contracts.StatusQuery)
	if err == nil {
		_ = value.Get(progress)
	}
	return progress
}
