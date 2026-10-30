package events

import (
	"encoding/json"
	"fmt"
	"math"
)

// SessionReducer reduces authoritative totals per scope; updates replace totals.
type SessionReducer struct {
	session  Session
	usage    map[string]Usage
	degraded bool
}

// NewSessionReducer starts a reducer for observations belonging to the supplied session identity.
func NewSessionReducer(correlation Correlation) *SessionReducer {
	return &SessionReducer{session: Session{Correlation: correlation, ID: correlation.SessionID, State: StateUnknown, Model: Model{SelectionPolicy: ModelUnknown}}, usage: map[string]Usage{}}
}

// Apply incorporates one normalized session event into the accumulated summary.
func (r *SessionReducer) Apply(event Event) error {
	switch event.Type {
	case SessionStarted:
		var start SessionStart
		if err := json.Unmarshal(event.Payload, &start); err != nil {
			return err
		}
		if start.Model.SelectionPolicy == "" {
			start.Model.SelectionPolicy = ModelUnknown
		}
		r.session.Model = start.Model
		r.session.State = StateRunning
	case ProcessExited:
		var exit ProcessExit
		if err := json.Unmarshal(event.Payload, &exit); err != nil {
			return err
		}
		r.session.State = StateExited
		if exit.Canceled {
			r.session.State = StateCanceled
		} else if exit.Error != "" || (exit.ExitCode != nil && *exit.ExitCode != 0) {
			r.session.State = StateFailed
		}
	case ResponseAccepted:
		var accepted Acceptance
		if err := json.Unmarshal(event.Payload, &accepted); err != nil {
			return err
		}
		r.session.State = StateRejected
		if accepted.Accepted {
			r.session.State = StateAccepted
		}
		r.session.Diagnostic = accepted.Diagnostic
	case CaptureDegraded:
		r.degraded = true
		r.session.CaptureDegraded = true
		r.session.CaptureComplete = false
		var end SessionEnd
		if err := json.Unmarshal(event.Payload, &end); err != nil {
			return err
		}
		r.session.Diagnostic = end.Diagnostic
	case SessionFinished:
		r.session.CaptureFinished = true
		var end SessionEnd
		if err := json.Unmarshal(event.Payload, &end); err != nil {
			return err
		}
		r.session.CaptureComplete = end.CaptureComplete && !r.degraded
		if end.Diagnostic != "" {
			r.session.Diagnostic = end.Diagnostic
		}
	case UsageReported:
		var report UsageReport
		if err := json.Unmarshal(event.Payload, &report); err != nil {
			return err
		}
		if report.Scope == "" {
			return fmt.Errorf("%w: usage scope", ErrInvalid)
		}
		if err := validateUsage(report.Usage); err != nil {
			return err
		}
		r.usage[report.Scope] = report.Usage
	}
	return nil
}

// Session returns the accumulated session summary.
func (r *SessionReducer) Session() Session {
	result := r.session
	var total Usage
	total.Complete = len(r.usage) > 0
	for _, usage := range r.usage {
		total.Known = total.Known || usage.Known
		total.Complete = total.Complete && usage.Known && usage.Complete
		values := []struct {
			sum   **int64
			value *int64
		}{{&total.InputTokens, usage.InputTokens}, {&total.CachedInputTokens, usage.CachedInputTokens}, {&total.CacheWriteInputTokens, usage.CacheWriteInputTokens}, {&total.OutputTokens, usage.OutputTokens}, {&total.ReasoningOutputTokens, usage.ReasoningOutputTokens}}
		for _, value := range values {
			if value.value == nil {
				continue
			}
			if *value.sum == nil {
				n := int64(0)
				*value.sum = &n
			}
			if **value.sum > math.MaxInt64-*value.value {
				result.Usage = Usage{}
				result.Diagnostic = "reported token total exceeds supported integer range"
				return result
			}
			**value.sum += *value.value
		}
	}
	result.Usage = total
	return result
}
