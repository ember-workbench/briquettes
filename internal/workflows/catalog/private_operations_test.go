package catalog

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
)

func TestGitPhasesAndPatchAreNotPublicOperations(t *testing.T) {
	for _, op := range []string{"git.checkout", "git.commit", "git.push", "patch.export"} {
		step := definition.Step{ID: "private", Operation: op, Worker: "coder", Routes: map[string]string{"completed": "end:done"}}
		_, err := testRegistry(t).Resolve(step.Operation, step.With)
		require.Error(t, err)
	}
}
