package events

import (
	"context"
	"encoding/json"
	"fmt"

	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

const workerTransformVersion = 2

// WorkerTransformer interprets factory capture lifecycle originals independently of native agent formats.
type WorkerTransformer struct{}

// Version identifies this transform's interpretation logic for generation selection.
func (WorkerTransformer) Version() int { return workerTransformVersion }

// Transform interprets a supported original while retaining its source-record attribution.
func (WorkerTransformer) Transform(ctx context.Context, record Record, body []byte) (TransformResult, error) {
	if err := ctx.Err(); err != nil {
		return TransformResult{}, err
	}
	if record.FormatVersion != FormatVersion {
		return TransformResult{}, ErrUnsupported
	}
	event := Event{Type: record.Format, Payload: json.RawMessage(body)}
	switch record.Format {
	case OutputChunk:
		payload, err := json.Marshal(struct {
			Stream   string `json:"stream"`
			Encoding string `json:"encoding"`
			Data     []byte `json:"data"`
		}{record.Stream, EncodingBase64, body})
		if err != nil {
			return TransformResult{}, err
		}
		event.Payload = payload
		event.RawOutput = true
	case ResponseReceived:
		payload, err := json.Marshal(record.Body)
		if err != nil {
			return TransformResult{}, err
		}
		event.Payload = payload
	case SessionStarted, SessionContext, ProcessExited, ResponseAccepted, SessionFinished, StreamsCompleted, CaptureDegraded, UsageReported:
		if !json.Valid(body) {
			return TransformResult{}, fmt.Errorf("%w: worker JSON", ErrInvalid)
		}
	default:
		return TransformResult{}, ErrUnsupported
	}
	result := TransformResult{Events: []Event{event}}
	if record.Format == SessionStarted && record.AttemptID != "" && record.Temporal != nil && record.Temporal.ActivityID != "" && record.Temporal.Attempt > 0 {
		result.Projection.Attempt = &executionmodel.Attempt{
			ID:                  record.AttemptID,
			TemporalExecutionID: record.TemporalExecutionID,
			StepID:              record.StepID,
			Visit:               record.Visit,
			WorkerID:            record.WorkerID,
			ActivityID:          record.Temporal.ActivityID,
			Attempt:             record.Temporal.Attempt,
			State:               StateUnknown,
			WorkerObserved:      true,
		}
	}
	return result, nil
}
