package api

import (
	"context"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

const historyUnavailableMessage = "execution history is not configured"

func (s *restServer) IngestHistoryRecords(ctx context.Context, request wire.IngestHistoryRecordsRequestObject) (wire.IngestHistoryRecordsResponseObject, error) {
	return wire.IngestHistoryRecords503JSONResponse{HistoryUnavailableJSONResponse: wire.HistoryUnavailableJSONResponse{Error: historyUnavailableMessage}}, nil
}

func (s *restServer) ListJobs(ctx context.Context, request wire.ListJobsRequestObject) (wire.ListJobsResponseObject, error) {
	return wire.ListJobs503JSONResponse{HistoryUnavailableJSONResponse: wire.HistoryUnavailableJSONResponse{Error: historyUnavailableMessage}}, nil
}

func (s *restServer) GetJobEvents(ctx context.Context, request wire.GetJobEventsRequestObject) (wire.GetJobEventsResponseObject, error) {
	return wire.GetJobEvents503JSONResponse{HistoryUnavailableJSONResponse: wire.HistoryUnavailableJSONResponse{Error: historyUnavailableMessage}}, nil
}

func (s *restServer) StreamJobEvents(ctx context.Context, request wire.StreamJobEventsRequestObject) (wire.StreamJobEventsResponseObject, error) {
	return wire.StreamJobEvents503JSONResponse{HistoryUnavailableJSONResponse: wire.HistoryUnavailableJSONResponse{Error: historyUnavailableMessage}}, nil
}

func (s *restServer) GetJobHistory(ctx context.Context, request wire.GetJobHistoryRequestObject) (wire.GetJobHistoryResponseObject, error) {
	return wire.GetJobHistory503JSONResponse{HistoryUnavailableJSONResponse: wire.HistoryUnavailableJSONResponse{Error: historyUnavailableMessage}}, nil
}

func (s *restServer) GetSourceRecord(ctx context.Context, request wire.GetSourceRecordRequestObject) (wire.GetSourceRecordResponseObject, error) {
	return wire.GetSourceRecord503JSONResponse{HistoryUnavailableJSONResponse: wire.HistoryUnavailableJSONResponse{Error: historyUnavailableMessage}}, nil
}
