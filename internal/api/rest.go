package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/logging"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

const (
	healthTimeout           = 3 * time.Second
	serviceName             = "software-factory"
	submitDescription       = http.MethodPost + " " + wire.JobsPath
	a2aDescription          = http.MethodPost + " " + wire.A2APath
	temporalUIURL           = "http://localhost:8233"
	attachmentPrefix        = "attachment; filename="
	artifactNotFoundMessage = "404 page not found"
)

type restServer struct {
	jobs   Jobs
	config Config
}

var _ wire.StrictServerInterface = (*restServer)(nil)

func (s *restServer) GetServiceInfo(context.Context, wire.GetServiceInfoRequestObject) (wire.GetServiceInfoResponseObject, error) {
	return wire.GetServiceInfo200JSONResponse{Service: serviceName, Submit: submitDescription, A2a: a2aDescription, TemporalUi: temporalUIURL}, nil
}

func (s *restServer) GetHealth(ctx context.Context, _ wire.GetHealthRequestObject) (wire.GetHealthResponseObject, error) {
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	if s.jobs.Health(ctx) != nil {
		return wire.GetHealth503JSONResponse{Ok: false}, nil
	}
	return wire.GetHealth200JSONResponse{Ok: true}, nil
}

func (s *restServer) SubmitJob(ctx context.Context, request wire.SubmitJobRequestObject) (wire.SubmitJobResponseObject, error) {
	ctx = logging.Enrich(ctx, slog.String(logging.Workflow, request.Body.Workflow))
	if request.Body.JobId != nil {
		ctx = jobLogContext(ctx, *request.Body.JobId)
	}
	result, err := s.jobs.Submit(ctx, fromWireRequest(*request.Body))
	if err == nil {
		logging.Enrich(ctx, slog.String(logging.JobID, result.JobID))
		return wire.SubmitJob202JSONResponse(toWireSubmission(result)), nil
	}
	slog.ErrorContext(ctx, "factory request failed", "error", err)
	if errors.Is(err, ErrInvalidJob) {
		return wire.SubmitJob400JSONResponse{InvalidRequestJSONResponse: wire.InvalidRequestJSONResponse{Error: err.Error()}}, nil
	}
	return wire.SubmitJob500JSONResponse{OperationalErrorJSONResponse: wire.OperationalErrorJSONResponse{Error: err.Error()}}, nil
}

func (s *restServer) GetJob(ctx context.Context, request wire.GetJobRequestObject) (wire.GetJobResponseObject, error) {
	ctx = jobLogContext(ctx, request.Id)
	result, err := s.jobs.Status(ctx, request.Id)
	if err == nil {
		return wire.GetJob200JSONResponse(toWireStatus(result)), nil
	}
	slog.ErrorContext(ctx, "factory request failed", "error", err)
	switch {
	case errors.Is(err, ErrInvalidJob):
		return wire.GetJob400JSONResponse{InvalidRequestJSONResponse: wire.InvalidRequestJSONResponse{Error: err.Error()}}, nil
	case errors.Is(err, ErrJobNotFound):
		return wire.GetJob404JSONResponse{JobNotFoundJSONResponse: wire.JobNotFoundJSONResponse{Error: err.Error()}}, nil
	default:
		return wire.GetJob500JSONResponse{OperationalErrorJSONResponse: wire.OperationalErrorJSONResponse{Error: err.Error()}}, nil
	}
}

func (s *restServer) CancelJob(ctx context.Context, request wire.CancelJobRequestObject) (wire.CancelJobResponseObject, error) {
	ctx = jobLogContext(ctx, request.Id)
	err := s.jobs.Cancel(ctx, request.Id)
	if err == nil {
		return wire.CancelJob202JSONResponse{JobId: request.Id, CancelRequested: true}, nil
	}
	slog.ErrorContext(ctx, "factory request failed", "error", err)
	switch {
	case errors.Is(err, ErrInvalidJob):
		return wire.CancelJob400JSONResponse{InvalidRequestJSONResponse: wire.InvalidRequestJSONResponse{Error: err.Error()}}, nil
	case errors.Is(err, ErrJobNotFound):
		return wire.CancelJob404JSONResponse{JobNotFoundJSONResponse: wire.JobNotFoundJSONResponse{Error: err.Error()}}, nil
	default:
		return wire.CancelJob500JSONResponse{OperationalErrorJSONResponse: wire.OperationalErrorJSONResponse{Error: err.Error()}}, nil
	}
}

func (s *restServer) DownloadArtifact(ctx context.Context, request wire.DownloadArtifactRequestObject) (wire.DownloadArtifactResponseObject, error) {
	ctx = jobLogContext(ctx, request.Id)
	if !execution.ValidID(request.Id) || s.config.Artifacts == nil {
		return artifactNotFound{}, nil
	}
	ref, err := s.config.Artifacts.Reference(request.Id, request.File)
	if err != nil {
		return artifactNotFound{}, nil
	}
	reader, err := s.config.Artifacts.Open(ctx, request.Id, ref)
	if err != nil {
		return wire.DownloadArtifact500JSONResponse{OperationalErrorJSONResponse: wire.OperationalErrorJSONResponse{Error: "artifact unavailable"}}, nil
	}
	disposition := attachmentPrefix + request.File
	return wire.DownloadArtifact200AsteriskResponse{Body: reader, ContentType: ref.MediaType, Headers: wire.DownloadArtifact200ResponseHeaders{ContentDisposition: &disposition}}, nil
}

// artifactNotFound preserves net/http's existing plain-text error and headers.
type artifactNotFound struct{}

func (artifactNotFound) VisitDownloadArtifactResponse(w http.ResponseWriter) error {
	http.Error(w, artifactNotFoundMessage, http.StatusNotFound)
	return nil
}
