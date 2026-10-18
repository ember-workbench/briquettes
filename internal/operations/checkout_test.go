package operations

import (
	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestCodeInputsDeclareGitSource(t *testing.T) {
	workers := map[string]contracts.WorkerDescriptor{"coder": {WorkspaceOwner: "coder", Operations: []string{"agent.run"}}}
	step := contracts.Step{ID: "implement", Operation: "agent.run", Worker: "coder", With: map[string]contracts.Binding{"result_contract": literal("implementation"), "task": literal("work"), "repository": literal("https://github.com/a/b.git"), "base_branch": literal("main"), "working_branch": literal("feature")}, Routes: map[string]string{"completed": "end:done"}}
	require.NoError(t, contracts.ValidateOperationStep(step, workers))
	step.With["candidate"] = literal(contracts.CandidateRef{Commit: "exact"})
	require.NoError(t, contracts.ValidateOperationStep(step, workers))
	step.With["checkout"] = literal(contracts.WorkspaceID{})
	require.Error(t, contracts.ValidateOperationStep(step, workers))
	delete(step.With, "checkout")
	for _, field := range []string{"repository", "base_branch", "working_branch"} {
		saved := step.With[field]
		delete(step.With, field)
		require.Error(t, contracts.ValidateOperationStep(step, workers))
		step.With[field] = saved
	}
	step.With = map[string]contracts.Binding{"result_contract": literal("review"), "task": literal("review"), "candidate": literal(contracts.CandidateRef{Commit: "exact"})}
	step.Routes = map[string]string{"approved": "end:done", "changes_requested": "end:done"}
	require.NoError(t, contracts.ValidateOperationStep(step, workers))
	delete(step.With, "candidate")
	require.Error(t, contracts.ValidateOperationStep(step, workers))
}

func TestGitPhasesAndPatchAreNotPublicOperations(t *testing.T) {
	for _, op := range []string{"git.checkout", "git.commit", "git.push", "patch.export"} {
		step := contracts.Step{ID: "private", Operation: op, Worker: "coder", Routes: map[string]string{"completed": "end:done"}}
		_, err := contracts.DescribeOperation(step)
		require.Error(t, err)
	}
}
