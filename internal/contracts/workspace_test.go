package contracts

import "testing"

func TestWorkspacePhaseIdentity(t *testing.T) {
	inv := Invocation{JobID: "job", StepID: "implement", Visit: 1, WorkerID: "coder", WorkerRevision: "revision", WorkflowDigest: "digest"}
	id := WorkspaceFor(inv, "coder")
	for _, phase := range []string{PhaseAgent, PhaseCheckout, PhaseCommit, PhasePush} {
		phaseInv := inv
		if phase != PhaseAgent {
			phaseInv = PhaseInvocation(inv, phase)
		}
		if len(phaseInv.StepID) > 80 {
			t.Fatal("private step ID too long")
		}
		if err := id.ValidateFor(phaseInv, "coder", phase); err != nil {
			t.Fatal(err)
		}
		for _, wrong := range []WorkspaceID{{JobID: "other", OwnerID: "coder", StepID: "implement", Visit: 1}, {JobID: "job", OwnerID: "coder", StepID: "other", Visit: 1}, {JobID: "job", OwnerID: "coder", StepID: "implement", Visit: 2}, {JobID: "job", OwnerID: "reviewer", StepID: "implement", Visit: 1}} {
			if err := wrong.ValidateFor(phaseInv, "coder", phase); err == nil {
				t.Fatalf("accepted %v for %s", wrong, phase)
			}
		}
	}
}
