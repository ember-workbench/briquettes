package main

import (
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/implement"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/report"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/review"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubci"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubpr"
)

func newStepRegistry() (*steps.Registry, error) {
	return steps.NewRegistry(codevisit.PrepareDescriptor(), codevisit.CommitDescriptor(), codevisit.PushDescriptor(), implement.Descriptor(), review.Descriptor(), report.Descriptor(), githubci.Descriptor(), githubpr.Descriptor())
}
