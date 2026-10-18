package operations

import (
	"testing"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/stretchr/testify/require"
)

func TestGitPhasesAndPatchAreNotPublicOperations(t *testing.T) {
	for _, op := range []string{"git.checkout", "git.commit", "git.push", "patch.export"} {
		step := contracts.Step{ID: "private", Operation: op, Worker: "coder", Routes: map[string]string{"completed": "end:done"}}
		_, err := Describe(step)
		require.Error(t, err)
	}
}
