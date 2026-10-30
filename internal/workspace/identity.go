package workspace

import (
	"fmt"

	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
)

// ID selects one configured step visit, never an activity attempt or pod.
// A new visit starts fresh; retries of the same visit retain its files.
type ID struct {
	ExecutionID string `json:"execution_id"`
	OwnerID     string `json:"owner_id"`
	StepID      string `json:"step_id"`
	Visit       int    `json:"visit"`
}

// For addresses the workspace of one configured step visit.
func For(inv stepcontract.Invocation, owner string) ID {
	return ID{ExecutionID: inv.ExecutionID, OwnerID: owner, StepID: inv.StepID, Visit: inv.Visit}
}

// ValidateFor checks the owner and the original or derived phase invocation.
func (id ID) ValidateFor(inv stepcontract.Invocation, owner, phase string) error {
	if !stepcontract.ValidID(id.ExecutionID) || !stepcontract.ValidID(id.StepID) || id.Visit < 1 || id.OwnerID != owner || id.ExecutionID != inv.ExecutionID || id.Visit != inv.Visit {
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
