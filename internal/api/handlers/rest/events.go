package rest

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/ember-workbench/briquettes/internal/api/handlers/internal/respond"
	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/events/transport"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

const (
	historyUnavailableMessage = "execution history is not configured"
	historyFailureMessage     = "execution history is unavailable"
	eventsPath                = wire.EventsPath
)

// EventsConfig supplies the application services at the HTTP composition seam.
type EventsConfig struct {
	Ingestor *events.Ingestor
	Queries  *events.Queries
}

// IngestEvents validates and stores an authenticated source-record batch.
func (s *restServer) IngestEvents(ctx context.Context, request wire.IngestEventsRequestObject) (wire.IngestEventsResponseObject, error) {
	if s.config.Events == nil || s.config.Events.Ingestor == nil {
		return unavailableEvents(), nil
	}
	records := make([]events.Record, len(request.Body.Events))
	for i, record := range request.Body.Events {
		decoded, err := transport.FromRecord(record)
		if err != nil {
			return eventFailureFor(ctx, err), nil
		}
		records[i] = decoded
	}
	ids, err := s.config.Events.Ingestor.Ingest(ctx, records)
	if err != nil {
		return eventFailureFor(ctx, err), nil
	}
	return wire.IngestEvents200JSONResponse{EventIds: ids}, nil
}

// ListExecutions translates execution filters and pagination into an application query.
func (s *restServer) ListExecutions(ctx context.Context, request wire.ListExecutionsRequestObject) (wire.ListExecutionsResponseObject, error) {
	if s.config.Executions == nil {
		return unavailableEvents(), nil
	}
	cursor, err := events.ParseCursor(valueOf(request.Params.Cursor))
	if err != nil {
		return eventFailureFor(ctx, err), nil
	}
	page, err := s.config.Executions.Executions(ctx, executionmodel.Filter{After: cursor, Limit: valueOf(request.Params.Limit), Repository: valueOf(request.Params.Repository), Status: valueOf(request.Params.Status)})
	if err != nil {
		return eventFailureFor(ctx, err), nil
	}
	result := wire.ExecutionPage{Items: make([]wire.Execution, len(page.Items)), NextCursor: page.NextCursor}
	for i, execution := range page.Items {
		result.Items[i] = toWireStatus(execution)
	}
	return wire.ListExecutions200JSONResponse(result), nil
}

// GetExecutionEvents returns a cursor-paged set of normalized execution events.
func (s *restServer) GetExecutionEvents(ctx context.Context, request wire.GetExecutionEventsRequestObject) (wire.GetExecutionEventsResponseObject, error) {
	if s.config.Events == nil || s.config.Events.Queries == nil {
		return unavailableEvents(), nil
	}
	ctx = executionLogContext(ctx, request.Id)
	cursor, err := events.ParseCursor(valueOf(request.Params.Cursor))
	if err != nil {
		return eventFailureFor(ctx, err), nil
	}
	filter := events.Filter{ExecutionID: request.Id, After: cursor, Limit: valueOf(request.Params.Limit), SessionID: valueOf(request.Params.SessionId), AttemptID: valueOf(request.Params.AttemptId), Source: valueOf(request.Params.Source), Type: valueOf(request.Params.Type), IncludeRaw: valueOf(request.Params.IncludeRaw)}
	page, err := s.config.Events.Queries.Output(ctx, filter)
	if err != nil {
		return eventFailureFor(ctx, err), nil
	}
	return wire.GetExecutionEvents200JSONResponse(toWireEventPage(page)), nil
}

// StreamExecutionEvents validates the resume cursor and creates a bounded SSE response.
func (s *restServer) StreamExecutionEvents(ctx context.Context, request wire.StreamExecutionEventsRequestObject) (wire.StreamExecutionEventsResponseObject, error) {
	if s.config.Events == nil || s.config.Events.Queries == nil {
		return unavailableEvents(), nil
	}
	ctx = executionLogContext(ctx, request.Id)
	cursor := valueOf(request.Params.Cursor)
	if request.Params.LastEventID != nil {
		cursor = *request.Params.LastEventID
	}
	after, err := events.ParseCursor(cursor)
	if err != nil {
		return eventFailureFor(ctx, err), nil
	}
	filter := events.Filter{ExecutionID: request.Id, After: after, Limit: events.DefaultPageSize, SessionID: valueOf(request.Params.SessionId), AttemptID: valueOf(request.Params.AttemptId), Source: valueOf(request.Params.Source), Type: valueOf(request.Params.Type), IncludeRaw: valueOf(request.Params.IncludeRaw)}
	page, err := s.config.Events.Queries.Output(ctx, filter)
	if err != nil {
		return eventFailureFor(ctx, err), nil
	}
	if s.config.Executions == nil {
		return unavailableEvents(), nil
	}
	return eventStream{ctx: ctx, queries: s.config.Events.Queries, states: s.config.Executions, filter: filter, initial: page}, nil
}

// GetExecutionDetail maps application detail into the generated REST response.
func (s *restServer) GetExecutionDetail(ctx context.Context, request wire.GetExecutionDetailRequestObject) (wire.GetExecutionDetailResponseObject, error) {
	if s.config.Executions == nil {
		return unavailableEvents(), nil
	}
	ctx = executionLogContext(ctx, request.Id)
	result, err := s.config.Executions.State(ctx, request.Id)
	if err != nil {
		return eventFailureFor(ctx, err), nil
	}
	return wire.GetExecutionDetail200JSONResponse(toWireDetail(result)), nil
}

// GetSourceRecord returns immutable source bytes or an artifact reference and processing state.
func (s *restServer) GetSourceRecord(ctx context.Context, request wire.GetSourceRecordRequestObject) (wire.GetSourceRecordResponseObject, error) {
	if s.config.Events == nil || s.config.Events.Queries == nil {
		return unavailableEvents(), nil
	}
	ctx = executionLogContext(ctx, request.Id)
	result, err := s.config.Events.Queries.OutputRecord(ctx, request.Id, request.Record)
	if err != nil {
		return eventFailureFor(ctx, err), nil
	}
	return wire.GetSourceRecord200JSONResponse{Record: toWireOutputSource(result), Processing: wire.SourceProcessing{Status: wire.SourceProcessingStatus(result.Processing.Status), Generation: int64(result.Processing.Generation), TransformVersion: int64(result.Processing.TransformVersion), Diagnostic: optionalString(result.Processing.Diagnostic)}}, nil
}

type eventFailure struct {
	status  int
	message string
}

func unavailableEvents() eventFailure {
	return eventFailure{http.StatusServiceUnavailable, historyUnavailableMessage}
}
func eventFailureFor(ctx context.Context, err error) eventFailure {
	switch {
	case errors.Is(err, events.ErrInvalid):
		return eventFailure{http.StatusBadRequest, err.Error()}
	case errors.Is(err, events.ErrTooLarge):
		return eventFailure{http.StatusRequestEntityTooLarge, err.Error()}
	case errors.Is(err, events.ErrConflict):
		return eventFailure{http.StatusConflict, err.Error()}
	case errors.Is(err, events.ErrNotFound):
		return eventFailure{http.StatusNotFound, err.Error()}
	default:
		slog.ErrorContext(ctx, "history request failed", "error", err)
		return eventFailure{http.StatusServiceUnavailable, historyFailureMessage}
	}
}
func (f eventFailure) write(w http.ResponseWriter) error {
	w.Header().Set(respond.ContentTypeHeader, respond.JSONMediaType)
	w.WriteHeader(f.status)
	return json.NewEncoder(w).Encode(wire.Error{Error: f.message})
}

// VisitIngestEventsResponse writes the generated ingestion error response.
func (f eventFailure) VisitIngestEventsResponse(w http.ResponseWriter) error {
	return f.write(w)
}

// VisitListExecutionsResponse writes the generated execution-list error response.
func (f eventFailure) VisitListExecutionsResponse(w http.ResponseWriter) error { return f.write(w) }

// VisitGetExecutionEventsResponse writes the generated event-page error response.
func (f eventFailure) VisitGetExecutionEventsResponse(w http.ResponseWriter) error { return f.write(w) }

// VisitStreamExecutionEventsResponse writes the generated stream error response.
func (f eventFailure) VisitStreamExecutionEventsResponse(w http.ResponseWriter) error {
	return f.write(w)
}

// VisitGetExecutionDetailResponse writes the generated execution-detail error response.
func (f eventFailure) VisitGetExecutionDetailResponse(w http.ResponseWriter) error { return f.write(w) }

// VisitGetSourceRecordResponse writes the generated source-record error response.
func (f eventFailure) VisitGetSourceRecordResponse(w http.ResponseWriter) error { return f.write(w) }
