package workspace

import (
	"crypto/sha256"
	"fmt"

	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
)

const (
	// PhaseCheckout names the checkout phase of a prepared code visit.
	PhaseCheckout = "checkout"
	// PhaseAgent names the agent phase of a prepared code visit.
	PhaseAgent = "agent"
	// PhaseCommit names the commit phase of a prepared code visit.
	PhaseCommit = "commit"
	// PhasePush names the push phase of a prepared code visit.
	PhasePush = "push"
)

// PhaseInvocation derives a private phase receipt identity from the logical step invocation.
func PhaseInvocation(inv stepcontract.Invocation, phase string) stepcontract.Invocation {
	sum := sha256.Sum256([]byte(inv.StepID + "\x00" + phase))
	inv.StepID = fmt.Sprintf("%s%x", InternalStepPrefix, sum)
	return inv
}

// InternalStepPrefix reserves the namespace used for private phase receipt identities.
const InternalStepPrefix = "internal-"
