package executions

import (
	"encoding/json"

	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

// presentDetail translates authoritative execution and phase observations.
// An accepted response alone cannot finish a visit. Each typed activity completes
// its own step independently of later configured Git operations.
func presentDetail(value *Detail, registry *steps.Registry) {
	var snapshot executionmodel.Snapshot
	_ = json.Unmarshal(value.Execution.AcceptedSnapshot, &snapshot)
	value.PendingOperations = make(map[string]*[]PendingOperation)
	for _, execution := range value.TemporalExecutions {
		value.PendingOperations[execution.ID] = pendingOperations(value.Execution.AcceptedSnapshot, execution.PendingActivities, registry)
	}
	configured := map[string]definition.Step{}
	for _, step := range snapshot.Definition.Steps {
		configured[step.ID] = step
	}
	for i := range value.Attempts {
		attempt := &value.Attempts[i]
		step := configured[attempt.StepID]
		attempt.Operation = step.Type
		attempt.Phase = ""
		if descriptor, err := registry.Resolve(step.Type); err == nil {
			for _, phase := range descriptor.Phases {
				if phase.Activity == attempt.ActivityType {
					if phase.Name != steps.ActivityPhase {
						attempt.Phase = phase.Name
					}
					break
				}
			}
		}
	}
	for i := range value.Visits {
		visit := &value.Visits[i]
		step := configured[visit.StepID]
		visit.Operation = step.Type
		descriptor, _ := registry.Resolve(step.Type)
		visit.State = visitState(*visit, *value, descriptor, step.Poll)
	}
}
func terminalState(state string) bool {
	switch state {
	case events.StateCompleted, events.StateFailed, events.StateCanceled, events.StateTimedOut, events.StateTerminated, events.StateContinued:
		return true
	}
	return false
}
func finalVisitState(raw json.RawMessage, descriptor steps.Descriptor) (string, bool) {
	var result steps.Result
	if json.Unmarshal(raw, &result) != nil || result.Outcome == "" || result.Exports == nil {
		return "", false
	}
	if descriptor.OutcomeState != nil {
		return string(descriptor.OutcomeState(result.Outcome)), true
	}
	return events.StateCompleted, true
}
func visitState(visit executionmodel.Visit, value Detail, descriptor steps.Descriptor, poll *definition.PollPolicy) string {
	// These results come from the final workflow result, not an intermediate activity.
	if state, ok := finalVisitState(visit.Result, descriptor); ok {
		return state
	}
	if visit.State == events.StateCompleted || visit.State == events.StateFailed {
		return visit.State
	}
	state := value.Execution.State
	active := value.Execution.ObservationScope == visit.TemporalExecutionID
	for _, execution := range value.TemporalExecutions {
		if execution.ID == visit.TemporalExecutionID {
			state = execution.State
			break
		}
	}
	if active && terminalState(value.Execution.State) {
		state = value.Execution.State
	}
	latest := map[string]executionmodel.Attempt{}
	observed := false
	for _, attempt := range value.Attempts {
		if visit.ID == "" || attempt.VisitID != visit.ID {
			continue
		}
		observed = true
		previous, exists := latest[attempt.ActivityID]
		if !exists || attempt.Attempt >= previous.Attempt {
			latest[attempt.ActivityID] = attempt
		}
	}
	// The owner's pure completion rule validates the direct activity result.
	for _, attempt := range latest {
		if attempt.State != events.StateCompleted {
			continue
		}
		for _, phase := range descriptor.Phases {
			if phase.Activity != attempt.ActivityType || phase.Completion == nil {
				continue
			}
			var facts struct {
				Input  json.RawMessage `json:"input"`
				Result json.RawMessage `json:"result"`
			}
			if json.Unmarshal(attempt.Details, &facts) != nil {
				continue
			}
			if completion, err := phase.Completion(facts.Input, facts.Result); err == nil {
				pollOutcome := ""
				if poll != nil {
					pollOutcome = poll.Outcome
				}
				if completion.FinalFor(pollOutcome) {
					return string(completion.State)
				}
			}
		}
	}
	if terminalState(state) {
		return state
	}
	for _, attempt := range latest {
		if attempt.State == events.StateRunning {
			return events.StateRunning
		}
	}
	// A failed attempt can be followed by a pending retry. The execution owner,
	// not an intermediate attempt observation, determines terminal failure.
	if active && !terminalState(state) {
		if pending := value.PendingOperations[visit.TemporalExecutionID]; pending != nil {
			for _, operation := range *pending {
				if operation.StepID == visit.StepID && int(operation.Visit) == visit.Visit {
					return events.StateRunning
				}
			}
		}
	}
	// A failed attempt is evidence about that attempt, not a terminal visit.
	// Retry policy and workflow handling can keep the logical visit active.
	if active && observed && !terminalState(state) {
		return events.StateRunning
	}
	for _, session := range value.Sessions {
		if visit.ID != "" && session.VisitID == visit.ID {
			observed = true
		}
	}
	if active && observed {
		return events.StateRunning
	}
	return events.StateWaiting
}
