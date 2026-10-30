package codevisit

import (
	"encoding/json"
	"fmt"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// Phases describes the existing checkout, agent, commit and push sequence.
// Only a validated push result establishes completion of this sequence.
func Phases(agentActivity string) []steps.Phase {
	var phases []steps.Phase
	for _, item := range []struct{ name, activity string }{{workspace.PhaseCheckout, CheckoutActivity}, {workspace.PhaseAgent, agentActivity}, {workspace.PhaseCommit, CommitWorkspaceActivity}, {workspace.PhasePush, PushCandidateActivity}} {
		name := item.name
		phase := steps.Phase{Name: name, Activity: item.activity}
		if name != workspace.PhaseAgent {
			phase.Invocation = func(inv steps.Invocation) steps.Invocation { return workspace.PhaseInvocation(inv, name) }
		}
		if name == workspace.PhasePush {
			phase.Completion = pushCompletion
		}
		phases = append(phases, phase)
	}
	return phases
}
func pushCompletion(input, result json.RawMessage) (steps.Completion, error) {
	var supplied PushInput
	var pushed PushResult
	if err := steps.Decode(input, &supplied); err != nil {
		return steps.Completion{}, err
	}
	if err := steps.Decode(result, &pushed); err != nil {
		return steps.Completion{}, err
	}
	if err := ValidateCandidate(supplied.Candidate); err != nil {
		return steps.Completion{}, err
	}
	if pushed.Outcome != OutcomeCompleted || pushed.Repository != supplied.Candidate.Repository || pushed.Commit != supplied.Candidate.Commit || pushed.WorkingBranch != supplied.Candidate.WorkingBranch {
		return steps.Completion{}, fmt.Errorf("push result does not match candidate")
	}
	return steps.Completion{State: steps.CompletionCompleted}, nil
}
