package catalog

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
)

func TestRemovedCheckoutAndPatchTypesAreRejected(t *testing.T) {
	for _, op := range []string{"git.checkout", "patch.export"} {
		step := definition.Step{ID: "private", Type: op, Worker: "coder", Routes: map[string]string{"completed": "end:done"}}
		_, err := testRegistry(t).Resolve(step.Type)
		require.Error(t, err)
	}
}
