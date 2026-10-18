package contracts

import (
	"crypto/sha256"
	"fmt"
)

const (
	PhaseCheckout = "checkout"
	PhaseAgent    = "agent"
	PhaseCommit   = "commit"
	PhasePush     = "push"
)

func WorkspaceFor(inv Invocation, owner string) WorkspaceID {
	return WorkspaceID{JobID: inv.JobID, OwnerID: owner, StepID: inv.StepID, Visit: inv.Visit}
}

func PhaseInvocation(inv Invocation, phase string) Invocation {
	sum := sha256.Sum256([]byte(inv.StepID + "\x00" + phase))
	inv.StepID = fmt.Sprintf("%s%x", InternalStepPrefix, sum)
	return inv
}

func (id WorkspaceID) ValidateFor(inv Invocation, owner, phase string) error {
	if !ValidJobID(id.JobID) || !ValidJobID(id.StepID) || id.Visit < 1 || id.OwnerID != owner || id.JobID != inv.JobID || id.Visit != inv.Visit {
		return fmt.Errorf("workspace identity does not match invocation")
	}
	expected := inv
	expected.StepID = id.StepID
	switch phase {
	case PhaseAgent:
	case PhaseCheckout, PhaseCommit, PhasePush:
		expected = PhaseInvocation(expected, phase)
	default:
		return fmt.Errorf("invalid workspace phase %q", phase)
	}
	if expected.StepID != inv.StepID {
		return fmt.Errorf("workspace step does not match invocation phase")
	}
	return nil
}
