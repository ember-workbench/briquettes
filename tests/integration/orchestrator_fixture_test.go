package integration

import (
	"github.com/ember-workbench/briquettes/internal/workflows/orchestrator"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/implement"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/report"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/review"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubci"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubpr"
)

func newTestOrchestrator() (*orchestrator.Orchestrator, error) {
	return orchestrator.New(orchestrator.StepRegistration{Descriptor: codevisit.PrepareDescriptor(), Executor: codevisit.PrepareExecutor{}}, orchestrator.StepRegistration{Descriptor: codevisit.CommitDescriptor(), Executor: codevisit.CommitExecutor{}}, orchestrator.StepRegistration{Descriptor: codevisit.PushDescriptor(), Executor: codevisit.PushExecutor{}}, orchestrator.StepRegistration{Descriptor: implement.Descriptor(), Executor: implement.Executor{}}, orchestrator.StepRegistration{Descriptor: review.Descriptor(), Executor: review.Executor{}}, orchestrator.StepRegistration{Descriptor: report.Descriptor(), Executor: report.Executor{}}, orchestrator.StepRegistration{Descriptor: githubci.Descriptor(), Executor: githubci.Executor{}}, orchestrator.StepRegistration{Descriptor: githubpr.Descriptor(), Executor: githubpr.Executor{}})
}
