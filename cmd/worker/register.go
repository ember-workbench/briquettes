package main

import (
	"fmt"

	workerhost "github.com/ember-workbench/briquettes/internal/worker"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubci"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubpr"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/implement"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/report"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/review"
)

func activityRegistrations(c configuration) ([]workerhost.Registration, error) {
	var registrations []workerhost.Registration
	for _, operation := range c.Descriptor.Operations {
		switch operation {
		case githubpr.Operation:
			registrations = append(registrations, workerhost.Activity(githubpr.ActivityName, c.PR.Create))
		case githubci.Operation:
			registrations = append(registrations, workerhost.Activity(githubci.ActivityName, c.GitHub.Inspect))
		case steps.OperationAgentRun:
			implementation := &implement.Activities{Agent: c.Agent, Workspaces: c.Workspaces, Receipts: c.Receipts, Checkouts: c.CodeVisit.Client}
			reviewer := &review.Activities{Agent: c.Agent, Workspaces: c.Workspaces, Receipts: c.Receipts, Checkouts: c.CodeVisit.Client}
			reporter := &report.Activities{Agent: c.Agent, Workspaces: c.Workspaces, Receipts: c.Receipts, Publisher: c.Publisher}
			registrations = append(registrations,
				workerhost.Activity(codevisit.CheckoutActivity, c.CodeVisit.Checkout),
				workerhost.Activity(codevisit.CommitWorkspaceActivity, c.CodeVisit.Commit),
				workerhost.Activity(codevisit.PushCandidateActivity, c.CodeVisit.Push),
				workerhost.Activity(implement.ActivityName, implementation.Implement),
				workerhost.Activity(review.ActivityName, reviewer.Review),
				workerhost.Activity(report.ActivityName, reporter.Report))
		default:
			return nil, fmt.Errorf("unsupported activity operation %s", operation)
		}
	}
	return registrations, nil
}
