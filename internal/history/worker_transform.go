package history

import (
	"context"
	"encoding/json"
	"fmt"
)

const workerTransformVersion = 2

type WorkerTransformer struct{}

func (WorkerTransformer) Version() int { return workerTransformVersion }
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
	if record.Format == SessionStarted && record.AttemptID != "" && record.Provider != nil && record.Provider.ActivityID != "" && record.Provider.Attempt > 0 {
		result.Projection.Attempt = &Attempt{
			ID:             record.AttemptID,
			ExecutionID:    record.ExecutionID,
			StepID:         record.StepID,
			Visit:          record.Visit,
			WorkerID:       record.WorkerID,
			ActivityID:     record.Provider.ActivityID,
			Attempt:        record.Provider.Attempt,
			State:          StateUnknown,
			WorkerObserved: true,
		}
	}
	return result, nil
}
