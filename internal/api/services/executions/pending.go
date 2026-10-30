package executions

import (
	"encoding/json"
	"time"

	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

const (
	observedScheduled       = "Scheduled"
	observedStarted         = "Started"
	observedCancelRequested = "CancelRequested"
	pendingUnknown          = "unknown"
	pendingQueued           = "queued"
	pendingRunning          = "running"
	pendingCancelRequested  = "cancel_requested"
)

// PendingOperation presents one observed pending activity using the owning step's phase metadata.
type PendingOperation struct {
	VisitID         string     `json:"visit_id"`
	StepID          string     `json:"step_id"`
	Visit           int64      `json:"visit"`
	Operation       string     `json:"operation"`
	Phase           string     `json:"phase,omitempty"`
	State           string     `json:"state"`
	Attempt         int        `json:"attempt"`
	ObservedAt      time.Time  `json:"observed_at"`
	LastHeartbeatAt *time.Time `json:"last_heartbeat_at,omitempty"`
}

func pendingOperations(raw json.RawMessage, snapshots *[]events.ActivitySnapshot, registry *steps.Registry) *[]PendingOperation {
	if snapshots == nil {
		return nil
	}
	var snapshot executionmodel.Snapshot
	if json.Unmarshal(raw, &snapshot) != nil {
		return nil
	}
	configured := map[string]definition.Step{}
	for _, step := range snapshot.Definition.Steps {
		configured[step.ID] = step
	}
	result := make([]PendingOperation, 0, len(*snapshots))
	for _, item := range *snapshots {
		id, visit, _, ok := steps.ParseActivityID(item.ActivityID)
		if !ok {
			continue
		}
		step, ok := configured[id]
		if !ok {
			continue
		}
		state := pendingUnknown
		switch item.State {
		case observedScheduled:
			state = pendingQueued
		case observedStarted:
			state = pendingRunning
		case observedCancelRequested:
			state = pendingCancelRequested
		}
		phaseName := ""
		if descriptor, err := registry.Resolve(step.Operation, step.With); err == nil {
			for _, phase := range descriptor.Phases {
				if phase.Activity == item.ActivityType {
					phaseName = phase.Name
					break
				}
			}
		}
		result = append(result, PendingOperation{StepID: step.ID, Visit: int64(visit), Operation: step.Operation, Phase: phaseName, State: state, Attempt: item.Attempt, ObservedAt: item.ObservedAt, LastHeartbeatAt: item.LastHeartbeatAt})
	}
	return &result
}
