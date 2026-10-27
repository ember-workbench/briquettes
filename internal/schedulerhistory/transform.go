package schedulerhistory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/operations"
	"github.com/ember-workbench/briquettes/internal/workspace"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/converter"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type SourceReader interface {
	Record(context.Context, string, string) (history.SourceDetail, error)
}

type Transformer struct {
	records   SourceReader
	bodies    history.BodyStore
	converter converter.DataConverter
}

func NewTransformer(records SourceReader, bodies history.BodyStore) *Transformer {
	return &Transformer{records: records, bodies: bodies, converter: converter.GetDefaultDataConverter()}
}
func (*Transformer) Version() int { return transformVersion }

func (t *Transformer) Transform(ctx context.Context, record history.Record, body []byte) (history.TransformResult, error) {
	if err := ctx.Err(); err != nil {
		return history.TransformResult{}, err
	}
	if record.Format != SourceFormat || record.FormatVersion != SourceVersion {
		return history.TransformResult{}, history.ErrUnsupported
	}
	var event historypb.HistoryEvent
	if err := proto.Unmarshal(body, &event); err != nil {
		return history.TransformResult{}, fmt.Errorf("%w: provider event: %v", history.ErrInvalid, err)
	}
	if record.Provider == nil || event.EventId != record.Provider.EventID {
		return history.TransformResult{}, fmt.Errorf("%w: provider event identity", history.ErrInvalid)
	}
	if _, known := enumspb.EventType_name[int32(event.EventType)]; !known {
		return history.TransformResult{}, history.ErrUnsupported
	}
	kind := eventKind(event.EventType)
	if kind == "" {
		return history.TransformResult{}, nil
	}
	providerJSON, err := protojson.Marshal(&event)
	if err != nil {
		return history.TransformResult{}, err
	}
	facts := eventFacts{Provider: providerJSON}
	projection := history.Projection{}
	correlation := history.Correlation{}
	switch event.EventType {
	case enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_STARTED, enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_COMPLETED, enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_FAILED, enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_CANCELED, enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_TIMED_OUT, enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_TERMINATED, enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_CONTINUED_AS_NEW:
		start := &event
		if event.EventType != enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_STARTED {
			start, err = t.original(ctx, record, firstHistoryEventID)
			if err != nil {
				return history.TransformResult{}, err
			}
		}
		snapshot, err := t.accepted(record, start)
		if err != nil {
			return history.TransformResult{}, err
		}
		encoded, err := json.Marshal(snapshot)
		if err != nil {
			return history.TransformResult{}, err
		}
		state := executionState(event.EventType)
		startedAt := providerTime(start.EventTime)
		orderTime := record.CapturedAt
		if startedAt != nil {
			orderTime = *startedAt
		}
		projection.Order = &history.ProjectionOrder{Sequence: event.EventId, ExecutionStartedAt: orderTime}
		projection.Run = &history.Run{
			ID:               record.RunID,
			Repository:       snapshot.Inputs[operations.FieldRepository],
			Workflow:         snapshot.Request.Workflow,
			State:            state,
			AcceptedSnapshot: encoded,
		}
		projection.Execution = &history.Execution{
			ID:               record.ExecutionID,
			RunID:            record.RunID,
			Provider:         executionProvider(record),
			State:            state,
			StartedAt:        startedAt,
			CollectionStatus: history.CollectionCollecting,
		}
		if state != history.StateRunning {
			projection.Execution.ClosedAt = providerTime(event.EventTime)
		}
		if event.EventType == enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_STARTED {
			facts.Input = encoded
		}
		if closed := event.GetWorkflowExecutionCompletedEventAttributes(); closed != nil {
			var result execution.Result
			if err := t.decode(closed.Result, &result); err != nil {
				return history.TransformResult{}, err
			}
			facts.Result, err = json.Marshal(result)
			if err != nil {
				return history.TransformResult{}, err
			}
			for _, visit := range result.History {
				resultBody, err := json.Marshal(visit.Result)
				if err != nil {
					return history.TransformResult{}, err
				}
				projection.Visits = append(projection.Visits, history.Visit{
					ExecutionID:    record.ExecutionID,
					StepID:         visit.Invocation.StepID,
					Visit:          visit.Invocation.Visit,
					WorkerID:       visit.Invocation.WorkerID,
					WorkerRevision: visit.Invocation.WorkerRevision,
					Result:         resultBody,
				})
			}
		}
	default:
		if scheduledID, startedID, attempt, activity := activityReferences(&event); activity {
			scheduled := &event
			if scheduledID != event.EventId {
				scheduled, err = t.original(ctx, record, scheduledID)
				if err != nil {
					return history.TransformResult{}, err
				}
			}
			attrs := scheduled.GetActivityTaskScheduledEventAttributes()
			if attrs == nil {
				return history.TransformResult{}, fmt.Errorf("%w: scheduled activity reference", history.ErrInvalid)
			}
			facts.ActivityType = attrs.GetActivityType().GetName()
			input, inv, err := t.activityInput(facts.ActivityType, attrs.Input)
			if err != nil {
				return history.TransformResult{}, err
			}
			facts.Input = input
			start, err := t.original(ctx, record, firstHistoryEventID)
			if err != nil {
				return history.TransformResult{}, err
			}
			snapshot, err := t.accepted(record, start)
			if err != nil {
				return history.TransformResult{}, err
			}
			inv = logicalInvocation(snapshot, inv)
			correlation = history.Correlation{
				StepID:         inv.StepID,
				Visit:          inv.Visit,
				WorkerID:       inv.WorkerID,
				WorkerRevision: inv.WorkerRevision,
			}
			if startedID > 0 && attempt == 0 {
				started, err := t.original(ctx, record, startedID)
				if err != nil {
					return history.TransformResult{}, err
				}
				attempt = int(started.GetActivityTaskStartedEventAttributes().GetAttempt())
			}
			ref := executionProvider(record)
			ref.ActivityID = attrs.ActivityId
			ref.Attempt = attempt
			ref.EventID = event.EventId
			facts.Reference = &ref
			orderTime := record.CapturedAt
			if at := providerTime(start.EventTime); at != nil {
				orderTime = *at
			}
			projection.Order = &history.ProjectionOrder{Sequence: event.EventId, ExecutionStartedAt: orderTime}
			projection.Visit = &history.Visit{
				ExecutionID:    record.ExecutionID,
				StepID:         inv.StepID,
				Visit:          inv.Visit,
				WorkerID:       inv.WorkerID,
				WorkerRevision: inv.WorkerRevision,
			}
			if completed := event.GetActivityTaskCompletedEventAttributes(); completed != nil {
				facts.Result, err = t.activityResult(facts.ActivityType, completed.Result)
				if err != nil {
					return history.TransformResult{}, err
				}
				projection.Visit.Result = facts.Result
			}
			if attempt > 0 {
				correlation.AttemptID = history.AttemptID(ref.Namespace, record.RunID, ref.RunID, ref.ActivityID, attempt)
				projection.Attempt = &history.Attempt{
					ID:           correlation.AttemptID,
					ExecutionID:  record.ExecutionID,
					StepID:       inv.StepID,
					Visit:        inv.Visit,
					WorkerID:     inv.WorkerID,
					ActivityID:   ref.ActivityID,
					ActivityType: facts.ActivityType,
					Attempt:      attempt,
					State:        activityState(event.EventType),
				}
			}
		}
	}
	payload, err := json.Marshal(facts)
	if err != nil {
		return history.TransformResult{}, err
	}
	if projection.Attempt != nil {
		projection.Attempt.Details = payload
	}
	return history.TransformResult{Events: []history.Event{{
		Correlation: correlation,
		Type:        kind,
		OccurredAt:  providerTime(event.EventTime),
		Payload:     payload,
	}}, Projection: projection}, nil
}

type eventFacts struct {
	Provider     json.RawMessage            `json:"provider"`
	ActivityType string                     `json:"activity_type,omitempty"`
	Reference    *history.ProviderReference `json:"provider_reference,omitempty"`
	Input        json.RawMessage            `json:"input,omitempty"`
	Result       json.RawMessage            `json:"result,omitempty"`
}

func (t *Transformer) original(ctx context.Context, record history.Record, eventID int64) (*historypb.HistoryEvent, error) {
	if eventID < firstHistoryEventID {
		return nil, fmt.Errorf("%w: missing provider event reference", history.ErrInvalid)
	}
	p := record.Provider
	id := history.SchedulerRecordID(p.Namespace, record.RunID, p.RunID, eventID)
	detail, err := t.records.Record(ctx, record.RunID, id)
	if errors.Is(err, history.ErrNotFound) {
		return nil, fmt.Errorf("%w: referenced event %d unavailable", history.ErrInvalid, eventID)
	}
	if err != nil {
		return nil, err
	}
	body, err := history.ReadBody(ctx, t.bodies, detail.Record)
	if err != nil {
		return nil, err
	}
	var event historypb.HistoryEvent
	if err := proto.Unmarshal(body, &event); err != nil {
		return nil, fmt.Errorf("%w: referenced event: %v", history.ErrInvalid, err)
	}
	return &event, nil
}

func (t *Transformer) decode(payloads *commonpb.Payloads, target any) error {
	if payloads == nil {
		return fmt.Errorf("%w: missing provider payload", history.ErrInvalid)
	}
	if err := t.converter.FromPayloads(payloads, target); err != nil {
		return fmt.Errorf("%w: decode provider payload: %v", history.ErrInvalid, err)
	}
	return nil
}

func (t *Transformer) accepted(record history.Record, event *historypb.HistoryEvent) (definition.Execution, error) {
	var snapshot definition.Execution
	if err := t.decode(event.GetWorkflowExecutionStartedEventAttributes().GetInput(), &snapshot); err != nil {
		return snapshot, err
	}
	if snapshot.RunID != record.RunID {
		return snapshot, fmt.Errorf("%w: accepted job mismatch", history.ErrInvalid)
	}
	return snapshot, nil
}

func executionProvider(record history.Record) history.ProviderReference {
	p := *record.Provider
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

func logicalInvocation(snapshot definition.Execution, inv execution.Invocation) execution.Invocation {
	for _, step := range snapshot.Definition.Steps {
		if step.Worker != inv.WorkerID {
			continue
		}
		for _, phase := range []string{workspace.PhaseCheckout, workspace.PhaseCommit, workspace.PhasePush} {
			base := inv
			base.StepID = step.ID
			if workspace.PhaseInvocation(base, phase).StepID == inv.StepID {
				inv.StepID = step.ID
				return inv
			}
		}
	}
	return inv
}
