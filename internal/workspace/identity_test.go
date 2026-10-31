package workspace

import (
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestWorkspaceIdentityIndependentOfStepVisit(t *testing.T) {
	inv := steps.Invocation{ExecutionID: "job", StepID: "implement", Visit: 1}
	id := For(inv, "development", "working")
	require.NoError(t, id.ValidateFor(inv, "development"))
	inv.StepID = "review"
	inv.Visit = 3
	require.Equal(t, id, For(inv, "development", "working"))
	require.NoError(t, id.ValidateFor(inv, "development"))
	for _, wrong := range []ID{
		{ExecutionID: "other", Group: "development", Name: "working"},
		{ExecutionID: "job", Group: "other", Name: "working"},
		{ExecutionID: "job", Group: "development", Name: "../outside"},
	} {
		require.Error(t, wrong.ValidateFor(inv, "development"))
	}
}
