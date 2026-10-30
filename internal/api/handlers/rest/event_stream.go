package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/ember-workbench/briquettes/internal/api/handlers/internal/respond"
	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	"github.com/ember-workbench/briquettes/internal/events"
)

const (
	eventStreamMediaType = "text/event-stream"
	streamCacheHeader    = "Cache-Control"
	streamCachePolicy    = "no-cache"
	streamBufferHeader   = "X-Accel-Buffering"
	streamBufferPolicy   = "no"
	streamEventName      = "agent-output"
	streamStateEventName = "execution-state"
	streamStateInterval  = time.Second
	streamHeartbeatFrame = ": heartbeat\n\n"
)

// eventStream implements the generated response visitor so the handler owns
// flushing, request cancellation and bounded socket writes without a relay goroutine.
type executionStateReader interface {
	State(context.Context, string) (executionapp.State, error)
}

type eventStream struct {
	states  executionStateReader
	ctx     context.Context
	queries *events.Queries
	filter  events.Filter
	initial events.EventPage
}

// VisitStreamExecutionEventsResponse owns the SSE response, resume cursor and bounded write lifecycle.
func (s eventStream) VisitStreamExecutionEventsResponse(w http.ResponseWriter) error {
	controller := http.NewResponseController(w)
	if err := controller.SetWriteDeadline(time.Now().Add(events.StreamWriteTimeout)); err != nil {
		return err
	}
	w.Header().Set(respond.ContentTypeHeader, eventStreamMediaType)
	w.Header().Set(streamCacheHeader, streamCachePolicy)
	w.Header().Set(streamBufferHeader, streamBufferPolicy)
	w.WriteHeader(http.StatusOK)
	if err := controller.Flush(); err != nil {
		return err
	}
	if err := controller.SetWriteDeadline(time.Time{}); err != nil {
		return err
	}
	poll := time.NewTicker(events.StreamPoll)
	defer poll.Stop()
	heartbeat := time.NewTicker(events.StreamHeartbeat)
	defer heartbeat.Stop()
	page := s.initial
	var lastState []byte
	var stateObservedAt time.Time
	publishState := func() error {
		state, err := s.states.State(s.ctx, s.filter.ExecutionID)
		if err != nil {
			return err
		}
		data, err := json.Marshal(toWireDetail(state))
		if err != nil {
			return err
		}
		stateObservedAt = time.Now()
		if bytes.Equal(data, lastState) {
			return nil
		}
		if err := writeStreamFrame(controller, w, fmt.Sprintf("event: %s\ndata: %s\n\n", streamStateEventName, data)); err != nil {
			return err
		}
		lastState = data
		return nil
	}
	for {
		if err := s.ctx.Err(); err != nil {
			return nil
		}
		if time.Since(stateObservedAt) >= streamStateInterval {
			if err := publishState(); err != nil {
				if s.ctx.Err() != nil {
					return nil
				}
				return err
			}
		}
		for _, event := range page.Items {
			data, err := json.Marshal(toWireEvent(event))
			if err != nil {
				return err
			}
			frame := fmt.Sprintf("id: %s\nevent: %s\ndata: %s\n\n", event.Cursor, streamEventName, data)
			if err := writeStreamFrame(controller, w, frame); err != nil {
				return err
			}
		}
		after, err := events.ParseCursor(page.NextCursor)
		if err != nil {
			return err
		}
		s.filter.After = after
		if len(page.Items) < s.filter.Limit {
			select {
			case <-s.ctx.Done():
				return nil
			case <-heartbeat.C:
				if err := writeStreamFrame(controller, w, streamHeartbeatFrame); err != nil {
					return err
				}
			case <-poll.C:
			}
		}
		page, err = s.queries.Output(s.ctx, s.filter)
		if err != nil {
			if s.ctx.Err() != nil {
				return nil
			}
			return err
		}
	}
}

func writeStreamFrame(controller *http.ResponseController, w http.ResponseWriter, frame string) error {
	if err := controller.SetWriteDeadline(time.Now().Add(events.StreamWriteTimeout)); err != nil {
		return err
	}
	if _, err := fmt.Fprint(w, frame); err != nil {
		return err
	}
	if err := controller.Flush(); err != nil {
		return err
	}
	return controller.SetWriteDeadline(time.Time{})
}
