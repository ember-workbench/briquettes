package operations

import (
	"testing"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/stretchr/testify/require"
)

func TestCheckoutAcceptsBranchOrCandidate(t *testing.T) {
	for _, fields := range []map[string]contracts.Binding{
		{"repository": literal("https://github.com/a/b.git"), "base_branch": literal("main"), "working_branch": literal("factory/job")},
		{"candidate": literal(contracts.CandidateRef{Repository: "https://github.com/a/b.git", Commit: "candidate", BaseCommit: "base"})},
	} {
		step := contracts.Step{Operation: "git.checkout", Worker: "coder", With: fields, Routes: map[string]string{"completed": "end:done"}}
		workers := map[string]contracts.WorkerDescriptor{"coder": {Operations: []string{"git.checkout"}}}
		require.NoError(t, ValidateStep(step, workers, nil))
		name, _, err := BuildInput(step, contracts.Invocation{}, contracts.BindingState{Workers: workers})
		require.NoError(t, err)
		require.Equal(t, "CheckoutV1", name)
		step.With["unexpected"] = literal("value")
		require.Error(t, ValidateStep(step, workers, nil))
	}
}

func TestCodeActivitiesRequireCheckout(t *testing.T) {
	for _, kind := range []string{"implementation", "review"} {
		step := contracts.Step{ID: kind, Worker: "coder", Persona: "coder", Operation: "agent.run", With: map[string]contracts.Binding{
			"result_contract": literal(kind), "instructions": literal("work"), "task": literal("task"),
		}, Routes: map[string]string{"completed": "end:done"}}
		if kind == "review" {
			step.With["candidate"] = literal(contracts.CandidateRef{Commit: "candidate"})
			step.Routes = map[string]string{"approved": "end:done", "changes_requested": "end:done"}
		}
		workers := map[string]contracts.WorkerDescriptor{"coder": {WorkspaceOwner: "coder", Personas: []string{"coder"}, Operations: []string{"agent.run"}}}
		personas := map[string]contracts.PersonaDescriptor{"coder": {ResultContracts: []string{kind}}}
		err := ValidateStep(step, workers, personas)
		require.ErrorContains(t, err, "checkout")
		step.With["checkout"] = contracts.Binding{From: "steps.checkout-coder.workspace"}
		require.NoError(t, ValidateStep(step, workers, personas))
	}
}
