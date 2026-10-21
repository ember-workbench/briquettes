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
	historyUnavailableMessage  = "execution history is not configured"
	historyFailureMessage      = "execution history is unavailable"
	historyIngestPath          = "/internal/history/records"
	historyAuthorizationScheme = transport.AuthorizationScheme
	historyAuthorizationHeader = transport.AuthorizationHeader
)

// HistoryConfig supplies the application services at the HTTP composition seam.
type HistoryConfig struct {
	Ingestor    *history.Ingestor
	Queries     *history.Queries
	IngestToken string
}

func (s *restServer) IngestHistoryRecords(ctx context.Context, request wire.IngestHistoryRecordsRequestObject) (wire.IngestHistoryRecordsResponseObject, error) {
	if s.config.History == nil || s.config.History.Ingestor == nil {
		return unavailableHistory(), nil
	}
	records := make([]history.Record, len(request.Body.Records))
	for i, record := range request.Body.Records {
		records[i] = transport.FromRecord(record)
	}
	ids, err := s.config.History.Ingestor.Ingest(ctx, records)
	if err != nil {
		return historyFailureFor(ctx, err), nil
	}
	return wire.IngestHistoryRecords200JSONResponse{RecordIds: ids}, nil
}

func (s *restServer) ListJobs(ctx context.Context, request wire.ListJobsRequestObject) (wire.ListJobsResponseObject, error) {
	if s.config.History == nil || s.config.History.Queries == nil {
		return unavailableHistory(), nil
	}
	cursor, err := history.ParseCursor(valueOf(request.Params.Cursor))
	if err != nil {
		return historyFailureFor(ctx, err), nil
	}
	page, err := s.config.History.Queries.Jobs(ctx, history.JobFilter{After: cursor, Limit: valueOf(request.Params.Limit), Repository: valueOf(request.Params.Repository), Status: valueOf(request.Params.Status)})
	if err != nil {
		return historyFailureFor(ctx, err), nil
	}
	result := wire.JobPage{Items: make([]wire.RecordedJob, len(page.Items)), NextCursor: page.NextCursor}
	for i, job := range page.Items {
		result.Items[i] = toWireJob(job)
	}
	return wire.ListJobs200JSONResponse(result), nil
}

func (s *restServer) GetJobEvents(ctx context.Context, request wire.GetJobEventsRequestObject) (wire.GetJobEventsResponseObject, error) {
	if s.config.History == nil || s.config.History.Queries == nil {
		return unavailableHistory(), nil
	}
	ctx = jobLogContext(ctx, request.Id)
	cursor, err := history.ParseCursor(valueOf(request.Params.Cursor))
	if err != nil {
		return historyFailureFor(ctx, err), nil
	}
	filter := history.Filter{JobID: request.Id, After: cursor, Limit: valueOf(request.Params.Limit), SessionID: valueOf(request.Params.SessionId), AttemptID: valueOf(request.Params.AttemptId), Source: valueOf(request.Params.Source), Type: valueOf(request.Params.Type), IncludeRaw: valueOf(request.Params.IncludeRaw)}
	page, err := s.config.History.Queries.Events(ctx, filter)
	if err != nil {
		return historyFailureFor(ctx, err), nil
	}
	return wire.GetJobEvents200JSONResponse(toWireEventPage(page)), nil
}

func (s *restServer) StreamJobEvents(ctx context.Context, request wire.StreamJobEventsRequestObject) (wire.StreamJobEventsResponseObject, error) {
	if s.config.History == nil || s.config.History.Queries == nil {
		return unavailableHistory(), nil
	}
	ctx = jobLogContext(ctx, request.Id)
	cursor := valueOf(request.Params.Cursor)
	if request.Params.LastEventID != nil {
		cursor = *request.Params.LastEventID
	}
	after, err := history.ParseCursor(cursor)
	if err != nil {
		return historyFailureFor(ctx, err), nil
	}
	filter := history.Filter{JobID: request.Id, After: after, Limit: history.DefaultPageSize, SessionID: valueOf(request.Params.SessionId), AttemptID: valueOf(request.Params.AttemptId), Source: valueOf(request.Params.Source), Type: valueOf(request.Params.Type), IncludeRaw: valueOf(request.Params.IncludeRaw)}
	page, err := s.config.History.Queries.Events(ctx, filter)
	if err != nil {
		return historyFailureFor(ctx, err), nil
	}
	return historyStream{ctx: ctx, queries: s.config.History.Queries, filter: filter, initial: page}, nil
}

func (s *restServer) GetJobHistory(ctx context.Context, request wire.GetJobHistoryRequestObject) (wire.GetJobHistoryResponseObject, error) {
	if s.config.History == nil || s.config.History.Queries == nil {
		return unavailableHistory(), nil
	}
	ctx = jobLogContext(ctx, request.Id)
	result, err := s.config.History.Queries.History(ctx, request.Id)
	if err != nil {
		return historyFailureFor(ctx, err), nil
	}
	return wire.GetJobHistory200JSONResponse(toWireHistory(result)), nil
}

func (s *restServer) GetSourceRecord(ctx context.Context, request wire.GetSourceRecordRequestObject) (wire.GetSourceRecordResponseObject, error) {
	if s.config.History == nil || s.config.History.Queries == nil {
		return unavailableHistory(), nil
	}
	ctx = jobLogContext(ctx, request.Id)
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
func (f historyFailure) VisitIngestHistoryRecordsResponse(w http.ResponseWriter) error {
	return f.write(w)
}
func (f historyFailure) VisitListJobsResponse(w http.ResponseWriter) error        { return f.write(w) }
func (f historyFailure) VisitGetJobEventsResponse(w http.ResponseWriter) error    { return f.write(w) }
func (f historyFailure) VisitStreamJobEventsResponse(w http.ResponseWriter) error { return f.write(w) }
func (f historyFailure) VisitGetJobHistoryResponse(w http.ResponseWriter) error   { return f.write(w) }
func (f historyFailure) VisitGetSourceRecordResponse(w http.ResponseWriter) error { return f.write(w) }
