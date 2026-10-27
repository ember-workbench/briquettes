package api

import (
	"encoding/json"
	"strings"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

const (
	blockedOutcome     = "blocked"
	unavailableOutcome = "unavailable"
)

// presentRunHistory translates existing execution evidence into application views.
// It does not maintain another projection or change persisted execution facts.
func presentRunHistory(value *history.RunHistory) {
	var snapshot definition.Execution
	_ = json.Unmarshal(value.Run.AcceptedSnapshot, &snapshot)
	steps := make(map[string]definition.Step, len(snapshot.Definition.Steps))
	for _, step := range snapshot.Definition.Steps {
		steps[step.ID] = step
	}
	for i := range value.Attempts {
		a := &value.Attempts[i]
		a.Operation = steps[a.StepID].Operation
		for _, phase := range []string{workspace.PhaseCheckout, workspace.PhaseAgent, workspace.PhaseCommit, workspace.PhasePush} {
			if strings.HasSuffix(a.ActivityID, "/"+phase) {
				a.Phase = phase
				break
			}
		}
		if agentAttempt(*a) {
			a.Phase = workspace.PhaseAgent
		}
	}
	for i := range value.Visits {
		visit := &value.Visits[i]
		visit.Operation = steps[visit.StepID].Operation
		visit.State = visitState(*visit, *value)
	}
}

func agentAttempt(a history.Attempt) bool {
	switch a.ActivityType {
	case agent.ImplementActivity, agent.AgentReviewActivity, agent.ReportActivity:
		return true
	}
	return false
}

func terminalState(state string) bool {
	switch state {
	case history.StateCompleted, history.StateFailed, history.StateCanceled, history.StateTimedOut, history.StateTerminated, history.StateContinued:
		return true
	}
	return false
}

func visitState(visit history.Visit, value history.RunHistory) string {
	state := value.Run.State
	active := len(value.Executions) == 0 || value.Executions[len(value.Executions)-1].ID == visit.ExecutionID
	for _, e := range value.Executions {
		if e.ID == visit.ExecutionID {
			state = e.State
			break
		}
	}
	if active && terminalState(value.Run.State) {
		state = value.Run.State
	}
	sessions := map[string]bool{}
	attempts := map[string]bool{}
	for _, s := range value.Sessions {
		if s.ExecutionID == visit.ExecutionID && s.StepID == visit.StepID && s.Visit == visit.Visit && s.WorkerID == visit.WorkerID {
			sessions[s.State] = true
		}
	}
	for _, a := range value.Attempts {
		if a.ExecutionID == visit.ExecutionID && a.StepID == visit.StepID && a.Visit == visit.Visit && a.WorkerID == visit.WorkerID && (visit.Operation != agent.Operation || agentAttempt(a)) {
			attempts[a.State] = true
		}
	}
	if !terminalState(state) && active && (sessions[history.StateRunning] || attempts[history.StateRunning]) {
		return history.StateRunning
	}
	var output struct {
		Outcome     string                      `json:"outcome"`
		Exports     *map[string]json.RawMessage `json:"exports"`
		Summary     *string                     `json:"summary"`
		CommitTitle *string                     `json:"commit_title"`
		Feedback    *string                     `json:"feedback"`
		Report      *string                     `json:"report"`
	}
	if json.Unmarshal(visit.Result, &output) == nil && output.Outcome != "" &&
		(visit.Operation != agent.Operation || output.Exports != nil || output.Summary != nil || output.CommitTitle != nil || output.Feedback != nil || output.Report != nil) {
		switch output.Outcome {
		case history.StateFailed, blockedOutcome, unavailableOutcome:
			return history.StateFailed
		}
		return history.StateCompleted
	}
	if sessions[history.StateAccepted] || sessions[history.StateExited] {
		return history.StateCompleted
	}
	if sessions[history.StateRejected] || sessions[history.StateFailed] {
		return history.StateFailed
	}
	if sessions[history.StateCanceled] {
		return history.StateCanceled
	}
	for _, s := range []string{history.StateCompleted, history.StateFailed, history.StateCanceled, history.StateTimedOut} {
		if attempts[s] {
			return s
		}
	}
	if terminalState(state) {
		return state
	}
	if !active && sessions[history.StateRunning] {
		return history.StateCompleted
	}
	return history.StateWaiting
}
