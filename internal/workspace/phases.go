package workspace

import (
	"crypto/sha256"
	"fmt"

	"github.com/ember-workbench/briquettes/internal/execution"
)

const (
	PhaseCheckout = "checkout"
	PhaseAgent    = "agent"
	PhaseCommit   = "commit"
	PhasePush     = "push"
)

func PhaseInvocation(inv execution.Invocation, phase string) execution.Invocation {
	sum := sha256.Sum256([]byte(inv.StepID + "\x00" + phase))
	inv.StepID = fmt.Sprintf("%s%x", InternalStepPrefix, sum)
	return inv
}

const InternalStepPrefix = "internal-"
