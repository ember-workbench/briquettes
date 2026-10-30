package integration

import (
	"github.com/ember-workbench/briquettes/internal/workflows/orchestrator"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubci"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubpr"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/implement"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/report"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/review"
)

func newTestOrchestrator() (*orchestrator.Orchestrator, error) {
	return orchestrator.New(orchestrator.StepRegistration{Descriptor: implement.Descriptor(), Executor: implement.Executor{}}, orchestrator.StepRegistration{Descriptor: review.Descriptor(), Executor: review.Executor{}}, orchestrator.StepRegistration{Descriptor: report.Descriptor(), Executor: report.Executor{}}, orchestrator.StepRegistration{Descriptor: githubci.Descriptor(), Executor: githubci.Executor{}}, orchestrator.StepRegistration{Descriptor: githubpr.Descriptor(), Executor: githubpr.Executor{}})
}
