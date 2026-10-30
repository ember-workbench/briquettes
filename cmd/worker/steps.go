package main

import (
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubci"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubpr"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/implement"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/report"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/review"
)

func newStepRegistry() (*steps.Registry, error) {
	return steps.NewRegistry(implement.Descriptor(), review.Descriptor(), report.Descriptor(), githubci.Descriptor(), githubpr.Descriptor())
}
