package executions

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"

	"github.com/ember-workbench/briquettes/internal/events"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

const (
	ObservationsCollecting   = "collecting"
	ObservationsComplete     = "complete"
	ObservationsIncomplete   = "incomplete"
	CaptureCapturing         = "capturing"
	CaptureComplete          = "complete"
	CaptureIncomplete        = "incomplete"
	captureIncompleteMessage = "Agent output capture is incomplete"
)

// State is the application read model shared by HTTP detail and live snapshots.
// Provider observations and execution configuration never cross this interface.
type State struct {
	Execution         executionmodel.Execution `json:"execution"`
	Visits            []Visit                  `json:"visits"`
	Attempts          []Attempt                `json:"attempts"`
	Sessions          []Session                `json:"sessions"`
	PendingOperations []PendingOperation       `json:"pending_operations"`
	CurrentVisitID    string                   `json:"current_visit_id,omitempty"`
	ObservationStatus string                   `json:"observation_status"`
	Processing        events.ProcessingSummary `json:"processing"`
}

type Visit struct {
	ID             string          `json:"id"`
	StepID         string          `json:"step_id"`
	Visit          int             `json:"visit"`
	WorkerID       string          `json:"worker_id"`
	WorkerRevision string          `json:"worker_revision,omitempty"`
	Operation      string          `json:"operation"`
	State          string          `json:"state"`
	Result         json.RawMessage `json:"result,omitempty"`
}

type Attempt struct {
	ID             string `json:"id"`
	VisitID        string `json:"visit_id,omitempty"`
	StepID         string `json:"step_id,omitempty"`
	Visit          int    `json:"visit,omitempty"`
	WorkerID       string `json:"worker_id,omitempty"`
	Operation      string `json:"operation,omitempty"`
	Phase          string `json:"phase,omitempty"`
	Attempt        int    `json:"attempt"`
	State          string `json:"state"`
	WorkerObserved bool   `json:"worker_observed"`
}

type Session struct {
	ID             string       `json:"id"`
	ExecutionID    string       `json:"execution_id"`
	VisitID        string       `json:"visit_id,omitempty"`
	AttemptID      string       `json:"attempt_id,omitempty"`
	StepID         string       `json:"step_id,omitempty"`
	Visit          int          `json:"visit,omitempty"`
	WorkerID       string       `json:"worker_id,omitempty"`
	WorkerRevision string       `json:"worker_revision,omitempty"`
	State          string       `json:"state"`
	Model          events.Model `json:"model"`
	Usage          events.Usage `json:"usage"`
	CaptureStatus  string       `json:"capture_status"`
	Diagnostic     string       `json:"diagnostic,omitempty"`
}

// State projects committed observations and current execution status using the
// same owner-derived phase and completion rules as detail queries.
func (q *Queries) State(ctx context.Context, id string) (State, error) {
	detail, err := q.Detail(ctx, id)
	if err != nil {
		return State{}, err
	}
	return applicationState(detail), nil
}

func applicationState(detail Detail) State {
	execution := detail.Execution
	execution.AcceptedSnapshot = nil
	result := State{Execution: execution, Visits: []Visit{}, Attempts: []Attempt{}, Sessions: []Session{}, PendingOperations: []PendingOperation{}, Processing: detail.Processing, ObservationStatus: ObservationsCollecting}
	activeScope := execution.ObservationScope
	if terminalState(execution.State) {
		result.ObservationStatus = ObservationsComplete
	}
	for _, instance := range detail.TemporalExecutions {
		if instance.CollectionStatus == events.CollectionUnavailable || instance.CollectionError != "" {
			result.ObservationStatus = ObservationsIncomplete
			break
		}
		if instance.CollectionStatus != events.CollectionComplete {
			result.ObservationStatus = ObservationsCollecting
		}
	}
	if detail.Processing.Failed > 0 || detail.Processing.Unsupported > 0 {
		result.ObservationStatus = ObservationsIncomplete
	} else if detail.Processing.Pending > 0 && result.ObservationStatus != ObservationsIncomplete {
		result.ObservationStatus = ObservationsCollecting
	}
	type visitKey struct {
		scope, step string
		number      int
	}
	persistedVisits := make(map[visitKey]string, len(detail.Visits))
	for _, v := range detail.Visits {
		persistedVisits[visitKey{v.TemporalExecutionID, v.StepID, v.Visit}] = v.ID
		result.Visits = append(result.Visits, Visit{ID: v.ID, StepID: v.StepID, Visit: v.Visit, WorkerID: v.WorkerID, WorkerRevision: v.WorkerRevision, Operation: v.Operation, State: v.State, Result: v.Result})
		if p := execution.ExecutionProgress; p != nil && activeScope != "" && !terminalState(execution.State) && v.TemporalExecutionID == activeScope && v.StepID == p.Step && v.Visit == p.Visit {
			result.CurrentVisitID = v.ID
		}
	}
	for _, a := range detail.Attempts {
		result.Attempts = append(result.Attempts, Attempt{ID: a.ID, VisitID: a.VisitID, StepID: a.StepID, Visit: a.Visit, WorkerID: a.WorkerID, Operation: a.Operation, Phase: a.Phase, Attempt: a.Attempt, State: a.State, WorkerObserved: a.WorkerObserved})
	}
	for _, s := range detail.Sessions {
		diagnostic := ""
		captureStatus := CaptureCapturing
		if s.CaptureComplete {
			captureStatus = CaptureComplete
		} else if s.CaptureFinished || s.CaptureDegraded || (terminalState(execution.State) && detail.Processing.Pending == 0) {
			captureStatus = CaptureIncomplete
			diagnostic = captureIncompleteMessage
			result.ObservationStatus = ObservationsIncomplete
		}
		result.Sessions = append(result.Sessions, Session{ID: s.ID, ExecutionID: execution.ID, VisitID: s.VisitID, AttemptID: s.AttemptID, StepID: s.StepID, Visit: s.Visit, WorkerID: s.WorkerID, WorkerRevision: s.WorkerRevision, State: s.State, Model: s.Model, Usage: s.Usage, CaptureStatus: captureStatus, Diagnostic: diagnostic})
	}
	for _, instance := range detail.TemporalExecutions {
		if instance.ID != activeScope || terminalState(execution.State) {
			continue
		}
		if items := detail.PendingOperations[instance.ID]; items != nil {
			for _, item := range *items {
				item.VisitID = persistedVisits[visitKey{instance.ID, item.StepID, int(item.Visit)}]
				result.PendingOperations = append(result.PendingOperations, item)
			}
		}
	}
	// Raw history and session capture can become available independently. Merge
	// their occurrence order instead of appending late evidence in arrival order.
	order := make(map[string]int, len(detail.VisitOrder))
	for i, id := range detail.VisitOrder {
		order[id] = i
	}
	slices.SortStableFunc(result.Visits, func(a, b Visit) int {
		ai, ok := order[a.ID]
		if !ok {
			ai = len(order)
		}
		bi, ok := order[b.ID]
		if !ok {
			bi = len(order)
		}
		return cmp.Compare(ai, bi)
	})
	return result
}
