package operations_test

import (
	"testing"

	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/operations"
	"github.com/stretchr/testify/require"
)

func TestGitPhasesAndPatchAreNotPublicOperations(t *testing.T) {
	for _, op := range []string{"git.checkout", "git.commit", "git.push", "patch.export"} {
		step := definition.Step{ID: "private", Operation: op, Worker: "coder", Routes: map[string]string{"completed": "end:done"}}
		_, err := operations.Describe(step.Operation, step.With)
		require.Error(t, err)
	}
}
