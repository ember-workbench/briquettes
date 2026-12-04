package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/ember-workbench/briquettes/internal/conversations"
	"github.com/ember-workbench/briquettes/internal/logging"
)

const (
	observationLifetime    = 5 * time.Minute
	observationHeartbeat   = 15 * time.Second
	streamWriteTimeout     = 10 * time.Second
	eventStreamContentType = "text/event-stream"
	eventChange            = "change"
	eventEnd               = "end"
	eventError             = "stream-error"
	eventHeartbeat         = "heartbeat"
)

type messageStream struct {
	ctx         context.Context
	service     *conversations.Service
	id, message string
	workItemID  string
}

func (s messageStream) VisitObserveConversationMessageResponse(w http.ResponseWriter) error {
	// Once streaming starts, failures must terminate this response locally rather
	// than invoke the generated handler's ordinary JSON error response.
	if err := s.stream(w); err != nil && s.ctx.Err() == nil {
		slog.WarnContext(s.ctx, "conversation stream write failed", logging.ConversationID, s.id, "message_id", s.message, logging.Error, err)
	}
	return nil
}

func (s messageStream) stream(w http.ResponseWriter) error {
	ctx, cancel := context.WithTimeout(s.ctx, observationLifetime)
	defer cancel()
	w.Header().Set(headerContentType, eventStreamContentType)
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(w)
	write := func(event string, value any) error {
		_ = controller.SetWriteDeadline(time.Now().Add(streamWriteTimeout))
		body, err := json.Marshal(value)
		if err != nil {
			return err
		}
		if _, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, body); err != nil {
			return err
		}
		if err := controller.Flush(); err != nil {
			return err
		}
		_ = controller.SetWriteDeadline(time.Time{})
		return nil
	}
	if err := write(eventChange, conversations.Event{MessageID: s.message, Kind: conversations.EventSnapshot}); err != nil {
		return err
	}
	changes := make(chan conversations.Event, 1)
	done := make(chan error, 1)
	go func() {
		done <- s.service.Observe(ctx, s.id, s.message, func(event conversations.Event) error {
			select {
			case changes <- event:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}, s.workItemID)
	}()
	defer func() { cancel(); <-done }()
	heartbeat := time.NewTicker(observationHeartbeat)
	defer heartbeat.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case event := <-changes:
			if err := write(eventChange, event); err != nil {
				return err
			}
		case err := <-done:
			// Restore the completion token for the joined goroutine in the defer.
			done <- err
			if err != nil && ctx.Err() == nil {
				slog.ErrorContext(ctx, "conversation observation failed", logging.ConversationID, s.id, "message_id", s.message, logging.Error, err)
				return write(eventError, map[string]string{"message": "Live updates interrupted. Refreshing canonical state is required."})
			}
			return write(eventEnd, map[string]string{"message_id": s.message})
		case <-heartbeat.C:
			if err := write(eventHeartbeat, struct{}{}); err != nil {
				return err
			}
		}
	}
}
