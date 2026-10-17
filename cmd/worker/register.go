package main

import (
	"context"
	"fmt"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
)

type invocationInput interface{ GetInvocation() contracts.Invocation }

// guard enforces worker identity at the SDK boundary while retaining each
// operation's concrete input/output type. It does not implement business work.
func guard[I invocationInput, O any](descriptor contracts.WorkerDescriptor, call func(context.Context, I) (O, error)) func(context.Context, I) (O, error) {
	return func(ctx context.Context, input I) (O, error) {
		inv := input.GetInvocation()
		if inv.WorkerID != descriptor.ID || inv.WorkerRevision != descriptor.Revision || !contracts.ValidJobID(inv.JobID) || !contracts.ValidJobID(inv.StepID) || inv.Visit < 1 || inv.Visit > 100 || inv.WorkflowDigest == "" {
			var zero O
			return zero, temporal.NewNonRetryableApplicationError("worker identity, revision or invocation mismatch", "InvalidWorkerInvocation", nil)
		}
		return call(ctx, input)
	}
}

// registerActivities exposes only advertised capabilities under stable wire names.
// Both CI versions remain registered for frozen V1 work; new catalogs select V2.
func registerActivities(executor worker.Worker, c configuration) error {
	for _, operation := range c.Descriptor.Operations {
		switch operation {
		case "workspace.prepare":
			executor.RegisterActivityWithOptions(guard(c.Descriptor, c.Git.Prepare), activity.RegisterOptions{Name: contracts.PrepareWorkspaceActivity})
		case "git.commit":
			executor.RegisterActivityWithOptions(guard(c.Descriptor, c.Git.Commit), activity.RegisterOptions{Name: contracts.CommitWorkspaceActivity})
		case "git.push":
			executor.RegisterActivityWithOptions(guard(c.Descriptor, c.Git.Push), activity.RegisterOptions{Name: contracts.PushCandidateActivity})
		case "patch.export":
			executor.RegisterActivityWithOptions(guard(c.Descriptor, c.Git.ExportPatch), activity.RegisterOptions{Name: contracts.ExportPatchActivity})
		case "github.pr.create":
			executor.RegisterActivityWithOptions(guard(c.Descriptor, c.PR.Create), activity.RegisterOptions{Name: contracts.CreateGitHubPRActivity})
		case "github.ci.inspect":
			executor.RegisterActivityWithOptions(guard(c.Descriptor, c.GitHub.InspectCommit), activity.RegisterOptions{Name: contracts.InspectGitHubCommitCIActivity})
			executor.RegisterActivityWithOptions(guard(c.Descriptor, c.GitHub.Inspect), activity.RegisterOptions{Name: contracts.InspectGitHubCIActivity})
		case "agent.run":
			for _, contract := range c.Agent.Persona.ResultContracts {
				switch contract {
				case "implementation":
					executor.RegisterActivityWithOptions(guard(c.Descriptor, c.Agent.Implement), activity.RegisterOptions{Name: contracts.ImplementActivity})
				case "review":
					executor.RegisterActivityWithOptions(guard(c.Descriptor, c.Agent.Review), activity.RegisterOptions{Name: contracts.AgentReviewActivity})
				case "report":
					executor.RegisterActivityWithOptions(guard(c.Descriptor, c.Agent.Report), activity.RegisterOptions{Name: contracts.ReportActivity})
				default:
					return fmt.Errorf("unsupported persona result contract %s", contract)
				}
			}
		default:
			return fmt.Errorf("unsupported activity operation %s", operation)
		}
	}
	return nil
}
