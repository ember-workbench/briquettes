package workspace

import (
	"testing"

	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
)

func TestWorkspacePhaseIdentity(t *testing.T) {
	inv := stepcontract.Invocation{ExecutionID: "job", StepID: "implement", Visit: 1, WorkerID: "coder", WorkerRevision: "revision", WorkflowDigest: "digest"}
	id := For(inv, "coder")
	expectedSteps := map[string]string{"agent": "implement",
		"checkout": "internal-d189fb3e7520492e9bc49d01776e9a72d50b20d831c6f53ac389a3888b22943e",
		"commit":   "internal-0acc1c870d33619f302ed8e6f36cbfdf918eb0e5ab36ce5f002edf4928bc0f26",
		"push":     "internal-938fcd9431926b9f5bdff9f911d2bb9b669962cc5ff598c0b750ef914eca86b9",
	}
	for _, phase := range []string{PhaseAgent, PhaseCheckout, PhaseCommit, PhasePush} {
		phaseInv := inv
		if phase != PhaseAgent {
			phaseInv = PhaseInvocation(inv, phase)
		}
		if phaseInv.StepID != expectedSteps[phase] {
			t.Fatalf("changed persisted phase identity for %s: %s", phase, phaseInv.StepID)
		}
		if len(phaseInv.StepID) > 80 {
			t.Fatal("private step ID too long")
		}
		if err := id.ValidateFor(phaseInv, "coder", phase); err != nil {
			t.Fatal(err)
		}
		for _, wrong := range []ID{{ExecutionID: "other", OwnerID: "coder", StepID: "implement", Visit: 1}, {ExecutionID: "job", OwnerID: "coder", StepID: "other", Visit: 1}, {ExecutionID: "job", OwnerID: "coder", StepID: "implement", Visit: 2}, {ExecutionID: "job", OwnerID: "reviewer", StepID: "implement", Visit: 1}} {
			if err := wrong.ValidateFor(phaseInv, "coder", phase); err == nil {
				t.Fatalf("accepted %v for %s", wrong, phase)
			}
		}
	}
}
