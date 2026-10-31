package main

import (
	"fmt"

	workerhost "github.com/ember-workbench/briquettes/internal/worker"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/implement"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/report"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/review"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubci"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubpr"
	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
)

func activityRegistrations(c configuration) ([]workerhost.Registration, error) {
	var registrations []workerhost.Registration
	if c.Runtime != nil {
		registrations = append(registrations, workerhost.Activity(workspaceflow.DescribeActivity, c.describeWorkspaceWorker))
	}
	for _, operation := range c.Descriptor.Operations {
		switch operation {
		case githubpr.Type:
			registrations = append(registrations, workerhost.Activity(githubpr.ActivityName, c.PR.Create))
		case githubci.Type:
			registrations = append(registrations, workerhost.Activity(githubci.ActivityName, c.GitHub.Inspect))
		case codevisit.TypePrepare:
			registrations = append(registrations, workerhost.Activity(codevisit.CheckoutActivity, c.CodeVisit.Checkout))
		case codevisit.TypeCommit:
			registrations = append(registrations, workerhost.Activity(codevisit.CommitWorkspaceActivity, c.CodeVisit.Commit))
		case codevisit.TypePush:
			registrations = append(registrations, workerhost.Activity(codevisit.PushCandidateActivity, c.CodeVisit.Push))
		case implement.Type:
			implementation := &implement.Activities{Agent: c.Agent, Workspaces: c.Workspaces, Receipts: c.Receipts, Checkouts: c.CodeVisit.Client}
			registrations = append(registrations, workerhost.Activity(implement.ActivityName, implementation.Implement))
		case review.Type:
			reviewer := &review.Activities{Agent: c.Agent, Workspaces: c.Workspaces, Receipts: c.Receipts, Checkouts: c.CodeVisit.Client}
			registrations = append(registrations, workerhost.Activity(review.ActivityName, reviewer.Review))
		case report.Type:
			reporter := &report.Activities{Agent: c.Agent, Workspaces: c.Workspaces, Receipts: c.Receipts, Publisher: c.Publisher}
			registrations = append(registrations, workerhost.Activity(report.ActivityName, reporter.Report))
		default:
			return nil, fmt.Errorf("unsupported activity operation %s", operation)
		}
	}
	return registrations, nil
}
