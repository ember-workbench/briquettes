package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/history/transport"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

const (
	historyUnavailableMessage = "execution history is not configured"
	historyFailureMessage     = "execution history is unavailable"
	eventsPath                = wire.EventsPath
)

// HistoryConfig supplies the application services at the HTTP composition seam.
type HistoryConfig struct {
	Ingestor *history.Ingestor
	Queries  *history.Queries
}

func (s *restServer) IngestEvents(ctx context.Context, request wire.IngestEventsRequestObject) (wire.IngestEventsResponseObject, error) {
	if s.config.History == nil || s.config.History.Ingestor == nil {
		return unavailableHistory(), nil
	}
	records := make([]history.Record, len(request.Body.Events))
	for i, record := range request.Body.Events {
		decoded, err := transport.FromRecord(record)
		if err != nil {
			return historyFailureFor(ctx, err), nil
		}
		records[i] = decoded
	}
	ids, err := s.config.History.Ingestor.Ingest(ctx, records)
	if err != nil {
		return historyFailureFor(ctx, err), nil
	}
	return wire.IngestEvents200JSONResponse{EventIds: ids}, nil
}

func (s *restServer) ListRuns(ctx context.Context, request wire.ListRunsRequestObject) (wire.ListRunsResponseObject, error) {
	if s.config.History == nil || s.config.History.Queries == nil {
		return unavailableHistory(), nil
	}
	cursor, err := history.ParseCursor(valueOf(request.Params.Cursor))
	if err != nil {
		return historyFailureFor(ctx, err), nil
	}
	page, err := s.config.History.Queries.Runs(ctx, history.RunFilter{After: cursor, Limit: valueOf(request.Params.Limit), Repository: valueOf(request.Params.Repository), Status: valueOf(request.Params.Status)})
	if err != nil {
		return historyFailureFor(ctx, err), nil
	}
	result := wire.RunPage{Items: make([]wire.Run, len(page.Items)), NextCursor: page.NextCursor}
	for i, job := range page.Items {
		result.Items[i] = toWireStatus(job)
	}
	return wire.ListRuns200JSONResponse(result), nil
}

func (s *restServer) GetRunEvents(ctx context.Context, request wire.GetRunEventsRequestObject) (wire.GetRunEventsResponseObject, error) {
	if s.config.History == nil || s.config.History.Queries == nil {
		return unavailableHistory(), nil
	}
	ctx = runLogContext(ctx, request.Id)
	cursor, err := history.ParseCursor(valueOf(request.Params.Cursor))
	if err != nil {
		return historyFailureFor(ctx, err), nil
	}
	filter := history.Filter{RunID: request.Id, After: cursor, Limit: valueOf(request.Params.Limit), SessionID: valueOf(request.Params.SessionId), AttemptID: valueOf(request.Params.AttemptId), Source: valueOf(request.Params.Source), Type: valueOf(request.Params.Type), IncludeRaw: valueOf(request.Params.IncludeRaw)}
	page, err := s.config.History.Queries.Events(ctx, filter)
	if err != nil {
		return historyFailureFor(ctx, err), nil
	}
	return wire.GetRunEvents200JSONResponse(toWireEventPage(page)), nil
}

func (s *restServer) StreamRunEvents(ctx context.Context, request wire.StreamRunEventsRequestObject) (wire.StreamRunEventsResponseObject, error) {
	if s.config.History == nil || s.config.History.Queries == nil {
		return unavailableHistory(), nil
	}
	ctx = runLogContext(ctx, request.Id)
	cursor := valueOf(request.Params.Cursor)
	if request.Params.LastEventID != nil {
		cursor = *request.Params.LastEventID
	}
	after, err := history.ParseCursor(cursor)
	if err != nil {
		return historyFailureFor(ctx, err), nil
	}
	filter := history.Filter{RunID: request.Id, After: after, Limit: history.DefaultPageSize, SessionID: valueOf(request.Params.SessionId), AttemptID: valueOf(request.Params.AttemptId), Source: valueOf(request.Params.Source), Type: valueOf(request.Params.Type), IncludeRaw: valueOf(request.Params.IncludeRaw)}
	page, err := s.config.History.Queries.Events(ctx, filter)
	if err != nil {
		return historyFailureFor(ctx, err), nil
	}
	return historyStream{ctx: ctx, queries: s.config.History.Queries, filter: filter, initial: page}, nil
}

func (s *restServer) GetRunHistory(ctx context.Context, request wire.GetRunHistoryRequestObject) (wire.GetRunHistoryResponseObject, error) {
	if s.config.History == nil || s.config.History.Queries == nil {
		return unavailableHistory(), nil
	}
	ctx = runLogContext(ctx, request.Id)
	result, err := s.config.History.Queries.History(ctx, request.Id)
	if err != nil {
		return historyFailureFor(ctx, err), nil
	}
	if s.runs != nil {
		if current, err := s.runs.Status(ctx, request.Id); err == nil && current.ID != "" {
			result.Run = current
		}
	}
	presentRunHistory(&result)
	return wire.GetRunHistory200JSONResponse(toWireHistory(result)), nil
}

func (s *restServer) GetSourceRecord(ctx context.Context, request wire.GetSourceRecordRequestObject) (wire.GetSourceRecordResponseObject, error) {
	if s.config.History == nil || s.config.History.Queries == nil {
		return unavailableHistory(), nil
	}
	ctx = runLogContext(ctx, request.Id)
	result, err := s.config.History.Queries.Record(ctx, request.Id, request.Record)
	if err != nil {
		return historyFailureFor(ctx, err), nil
	}
	return wire.GetSourceRecord200JSONResponse{Record: transport.ToRecord(result.Record), Processing: wire.SourceProcessing{Status: wire.SourceProcessingStatus(result.Processing.Status), Generation: int64(result.Processing.Generation), TransformVersion: int64(result.Processing.TransformVersion), Diagnostic: optionalString(result.Processing.Diagnostic)}}, nil
}

type historyFailure struct {
	status  int
	message string
}

func unavailableHistory() historyFailure {
	return historyFailure{http.StatusServiceUnavailable, historyUnavailableMessage}
}
func historyFailureFor(ctx context.Context, err error) historyFailure {
	switch {
	case errors.Is(err, history.ErrInvalid):
		return historyFailure{http.StatusBadRequest, err.Error()}
	case errors.Is(err, history.ErrTooLarge):
		return historyFailure{http.StatusRequestEntityTooLarge, err.Error()}
	case errors.Is(err, history.ErrConflict):
		return historyFailure{http.StatusConflict, err.Error()}
	case errors.Is(err, history.ErrNotFound):
		return historyFailure{http.StatusNotFound, err.Error()}
	default:
		slog.ErrorContext(ctx, "history request failed", "error", err)
		return historyFailure{http.StatusServiceUnavailable, historyFailureMessage}
	}
}
func (f historyFailure) write(w http.ResponseWriter) error {
	w.Header().Set(contentTypeHeader, jsonMediaType)
	w.WriteHeader(f.status)
	return json.NewEncoder(w).Encode(wire.Error{Error: f.message})
}
func (f historyFailure) VisitIngestEventsResponse(w http.ResponseWriter) error {
	return f.write(w)
}
func (f historyFailure) VisitListRunsResponse(w http.ResponseWriter) error        { return f.write(w) }
func (f historyFailure) VisitGetRunEventsResponse(w http.ResponseWriter) error    { return f.write(w) }
func (f historyFailure) VisitStreamRunEventsResponse(w http.ResponseWriter) error { return f.write(w) }
func (f historyFailure) VisitGetRunHistoryResponse(w http.ResponseWriter) error   { return f.write(w) }
func (f historyFailure) VisitGetSourceRecordResponse(w http.ResponseWriter) error { return f.write(w) }
