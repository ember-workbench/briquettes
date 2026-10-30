package repositories

import (
	"testing"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubci"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubpr"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/implement"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/report"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/review"
)

func testRegistry(t *testing.T) *steps.Registry {
	t.Helper()
	r, err := steps.NewRegistry(implement.Descriptor(), review.Descriptor(), report.Descriptor(), githubci.Descriptor(), githubpr.Descriptor())
	if err != nil {
		t.Fatal(err)
	}
	return r
}
