package temporal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/converter"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/ember-workbench/briquettes/internal/events"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
)

// SourceReader retrieves retained originals needed to correlate a Temporal event.
type SourceReader interface {
	Record(context.Context, string, string) (events.SourceDetail, error)
}

// Transformer interprets Temporal originals using registered step phase metadata.
type Transformer struct {
	registry  *stepcontract.Registry
	records   SourceReader
	bodies    events.BodyStore
	converter converter.DataConverter
}

// NewTransformer binds source lookup and the step registry without constructing concrete activities.
func NewTransformer(records SourceReader, bodies events.BodyStore, registry *stepcontract.Registry) *Transformer {
	return &Transformer{registry: registry, records: records, bodies: bodies, converter: converter.GetDefaultDataConverter()}
}

// Version identifies the current Temporal interpretation logic.
func (*Transformer) Version() int { return transformVersion }

// Transform normalizes one Temporal original and derives attributable projection updates.
func (t *Transformer) Transform(ctx context.Context, record events.Record, body []byte) (events.TransformResult, error) {
	if err := ctx.Err(); err != nil {
		return events.TransformResult{}, err
	}
	if record.Format != SourceFormat || record.FormatVersion != SourceVersion {
		return events.TransformResult{}, events.ErrUnsupported
	}
	var event historypb.HistoryEvent
	if err := proto.Unmarshal(body, &event); err != nil {
		return events.TransformResult{}, fmt.Errorf("%w: provider event: %v", events.ErrInvalid, err)
	}
	if record.Temporal == nil || event.EventId != record.Temporal.EventID {
		return events.TransformResult{}, fmt.Errorf("%w: provider event identity", events.ErrInvalid)
	}
	if _, known := enumspb.EventType_name[int32(event.EventType)]; !known {
		return events.TransformResult{}, events.ErrUnsupported
	}
	kind := eventKind(event.EventType)
	if kind == "" {
		return events.TransformResult{}, nil
	}
	providerJSON, err := protojson.Marshal(&event)
	if err != nil {
		return events.TransformResult{}, err
	}
	facts := eventFacts{TemporalEvent: providerJSON}
	projection := events.Projection{}
	correlation := events.Correlation{}
	switch event.EventType {
	case enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_STARTED, enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_COMPLETED, enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_FAILED, enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_CANCELED, enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_TIMED_OUT, enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_TERMINATED, enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_CONTINUED_AS_NEW:
		start := &event
		if event.EventType != enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_STARTED {
			start, err = t.original(ctx, record, firstHistoryEventID)
			if err != nil {
				return events.TransformResult{}, err
			}
		}
		snapshot, err := t.accepted(record, start)
		if err != nil {
			return events.TransformResult{}, err
		}
		encoded, err := json.Marshal(snapshot)
		if err != nil {
			return events.TransformResult{}, err
		}
		state := executionState(event.EventType)
		startedAt := providerTime(start.EventTime)
		orderTime := record.CapturedAt
		if startedAt != nil {
			orderTime = *startedAt
		}
		projection.Order = &events.ProjectionOrder{Sequence: event.EventId, ExecutionStartedAt: orderTime}
		projection.Execution = &executionmodel.Execution{
			ID:               record.ExecutionID,
			Repository:       snapshot.RepositoryID,
			Workflow:         snapshot.Request.Workflow,
			State:            state,
			AcceptedSnapshot: encoded,
		}
		projection.TemporalExecution = &events.TemporalExecution{
			ID:               record.TemporalExecutionID,
			ExecutionID:      record.ExecutionID,
			Temporal:         executionProvider(record),
			State:            state,
			StartedAt:        startedAt,
			CollectionStatus: events.CollectionCollecting,
		}
		if state != events.StateRunning {
			projection.TemporalExecution.ClosedAt = providerTime(event.EventTime)
		}
		if event.EventType == enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_STARTED {
			facts.Input = encoded
		}
		if closed := event.GetWorkflowExecutionCompletedEventAttributes(); closed != nil {
			var result executionmodel.Result
			if err := t.decode(closed.Result, &result); err != nil {
				return events.TransformResult{}, err
			}
			facts.Result, err = json.Marshal(result)
			if err != nil {
				return events.TransformResult{}, err
			}
			for _, visit := range result.Visits {
				resultBody, err := json.Marshal(visit.Result)
				if err != nil {
					return events.TransformResult{}, err
				}
				projection.Visits = append(projection.Visits, executionmodel.Visit{
					TemporalExecutionID: record.TemporalExecutionID,
					StepID:              visit.Invocation.StepID,
					Visit:               visit.Invocation.Visit,
					WorkerID:            visit.Invocation.WorkerID,
					WorkerRevision:      visit.Invocation.WorkerRevision,
					Result:              resultBody,
				})
			}
		}
	default:
		if scheduledID, startedID, attempt, activity := activityReferences(&event); activity {
			scheduled := &event
			if scheduledID != event.EventId {
				scheduled, err = t.original(ctx, record, scheduledID)
				if err != nil {
					return events.TransformResult{}, err
				}
			}
			attrs := scheduled.GetActivityTaskScheduledEventAttributes()
			if attrs == nil {
				return events.TransformResult{}, fmt.Errorf("%w: scheduled activity reference", events.ErrInvalid)
			}
			facts.ActivityType = attrs.GetActivityType().GetName()
			if facts.ActivityType == sessionCreationActivity || facts.ActivityType == sessionCompletionActivity {
				return events.TransformResult{}, nil
			}

			switch facts.ActivityType {
			case workspaceflow.DescribeActivity, workspaceflow.SetupActivity, workspaceflow.CleanupActivity:
				return events.TransformResult{}, nil
			case workspaceflow.SaveActivity:
				return t.workspaceSaved(ctx, record, &event, attrs, facts)
			}
			input, inv, err := t.activityInput(attrs.Input)
			if err != nil {
				return events.TransformResult{}, err
			}
			facts.Input = input
			start, err := t.original(ctx, record, firstHistoryEventID)
			if err != nil {
				return events.TransformResult{}, err
			}
			snapshot, err := t.accepted(record, start)
			if err != nil {
				return events.TransformResult{}, err
			}
			inv, phase, knownPhase := executionmodel.ResolveActivity(snapshot, inv, facts.ActivityType, t.registry)
			correlation = events.Correlation{
				StepID:         inv.StepID,
				Visit:          inv.Visit,
				WorkerID:       inv.WorkerID,
				WorkerRevision: inv.WorkerRevision,
			}
			if startedID > 0 && attempt == 0 {
				started, err := t.original(ctx, record, startedID)
				if err != nil {
					return events.TransformResult{}, err
				}
				attempt = int(started.GetActivityTaskStartedEventAttributes().GetAttempt())
			}
			ref := executionProvider(record)
			ref.ActivityID = attrs.ActivityId
			ref.Attempt = attempt
			ref.EventID = event.EventId
			facts.TemporalReference = &ref
			orderTime := record.CapturedAt
			if at := providerTime(start.EventTime); at != nil {
				orderTime = *at
			}
			projection.Order = &events.ProjectionOrder{Sequence: event.EventId, ExecutionStartedAt: orderTime}
			if knownPhase {
				projection.Visit = &executionmodel.Visit{
					TemporalExecutionID: record.TemporalExecutionID,
					StepID:              inv.StepID,
					Visit:               inv.Visit,
					WorkerID:            inv.WorkerID,
					WorkerRevision:      inv.WorkerRevision,
				}
			}
			if completed := event.GetActivityTaskCompletedEventAttributes(); completed != nil {
				facts.Result, err = t.activityResult(completed.Result)
				if err != nil {
					return events.TransformResult{}, err
				}
				workspaceStep := false
				for _, configured := range snapshot.Definition.Steps {
					if configured.ID == inv.StepID {
						workspaceStep = configured.Workspace != ""
						break
					}
				}
				if knownPhase && !workspaceStep && phase.Completion != nil {
					if completion, err := phase.Completion(facts.Input, facts.Result); err == nil {
						pollOutcome := ""
						for _, configured := range snapshot.Definition.Steps {
							if configured.ID == inv.StepID && configured.Poll != nil {
								pollOutcome = configured.Poll.Outcome
								break
							}
						}
						if completion.FinalFor(pollOutcome) {
							projection.Visit.State = string(completion.State)
						}
					}
				}
			}
			if attempt > 0 {
				correlation.AttemptID = events.AttemptID(ref.Namespace, record.ExecutionID, ref.RunID, ref.ActivityID, attempt)
				projection.Attempt = &executionmodel.Attempt{
					ID:                  correlation.AttemptID,
					TemporalExecutionID: record.TemporalExecutionID,
					StepID:              inv.StepID,
					Visit:               inv.Visit,
					WorkerID:            inv.WorkerID,
					ActivityID:          ref.ActivityID,
					ActivityType:        facts.ActivityType,
					Attempt:             attempt,
					State:               activityState(event.EventType),
				}
			}
		}
	}
	payload, err := json.Marshal(facts)
	if err != nil {
		return events.TransformResult{}, err
	}
	if projection.Attempt != nil {
		projection.Attempt.Details = payload
	}
	return events.TransformResult{Events: []events.Event{{
		Correlation: correlation,
		Type:        kind,
		OccurredAt:  providerTime(event.EventTime),
		Payload:     payload,
	}}, Projection: projection}, nil
}

type eventFacts struct {
	TemporalEvent     json.RawMessage           `json:"temporal_event"`
	ActivityType      string                    `json:"activity_type,omitempty"`
	TemporalReference *events.TemporalReference `json:"temporal_reference,omitempty"`
	Input             json.RawMessage           `json:"input,omitempty"`
	Result            json.RawMessage           `json:"result,omitempty"`
}

func (t *Transformer) original(ctx context.Context, record events.Record, eventID int64) (*historypb.HistoryEvent, error) {
	if eventID < firstHistoryEventID {
		return nil, fmt.Errorf("%w: missing provider event reference", events.ErrInvalid)
	}
	p := record.Temporal
	id := events.TemporalRecordID(p.Namespace, record.ExecutionID, p.RunID, eventID)
	detail, err := t.records.Record(ctx, record.ExecutionID, id)
	if errors.Is(err, events.ErrNotFound) {
		return nil, fmt.Errorf("%w: referenced event %d unavailable", events.ErrInvalid, eventID)
	}
	if err != nil {
		return nil, err
	}
	body, err := events.ReadBody(ctx, t.bodies, detail.Record)
	if err != nil {
		return nil, err
	}
	var event historypb.HistoryEvent
	if err := proto.Unmarshal(body, &event); err != nil {
		return nil, fmt.Errorf("%w: referenced event: %v", events.ErrInvalid, err)
	}
	return &event, nil
}

func (t *Transformer) decode(payloads *commonpb.Payloads, target any) error {
	if payloads == nil {
		return fmt.Errorf("%w: missing provider payload", events.ErrInvalid)
	}
	if err := t.converter.FromPayloads(payloads, target); err != nil {
		return fmt.Errorf("%w: decode provider payload: %v", events.ErrInvalid, err)
	}
	return nil
}

func (t *Transformer) accepted(record events.Record, event *historypb.HistoryEvent) (executionmodel.Snapshot, error) {
	var snapshot executionmodel.Snapshot
	if err := t.decode(event.GetWorkflowExecutionStartedEventAttributes().GetInput(), &snapshot); err != nil {
		return snapshot, err
	}
	if snapshot.ExecutionID != record.ExecutionID {
		return snapshot, fmt.Errorf("%w: accepted job mismatch", events.ErrInvalid)
	}
	return snapshot, nil
}

func executionProvider(record events.Record) events.TemporalReference {
	p := *record.Temporal
	p.EventID = 0
	p.ActivityID = ""
	p.Attempt = 0
	return p
}

func providerTime(value *timestamppb.Timestamp) *time.Time {
	if value == nil || !value.IsValid() {
		return nil
	}
	at := value.AsTime()
	return &at
}
