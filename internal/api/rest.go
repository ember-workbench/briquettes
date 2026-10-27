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
	submitDescription       = http.MethodPost + " " + wire.RunsPath
	a2aDescription          = http.MethodPost + " " + wire.A2APath
	attachmentPrefix        = "attachment; filename="
	artifactNotFoundMessage = "404 page not found"
)

type restServer struct {
	runs   Runs
	config Config
}

var _ wire.StrictServerInterface = (*restServer)(nil)

func (s *restServer) GetServiceInfo(context.Context, wire.GetServiceInfoRequestObject) (wire.GetServiceInfoResponseObject, error) {
	return wire.GetServiceInfo200JSONResponse{Service: serviceName, Submit: submitDescription, A2a: a2aDescription}, nil
}

func (s *restServer) GetHealth(ctx context.Context, _ wire.GetHealthRequestObject) (wire.GetHealthResponseObject, error) {
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	if s.runs.Health(ctx) != nil {
		return wire.GetHealth503JSONResponse{Ok: false}, nil
	}
	return wire.GetHealth200JSONResponse{Ok: true}, nil
}

func (s *restServer) SubmitRun(ctx context.Context, request wire.SubmitRunRequestObject) (wire.SubmitRunResponseObject, error) {
	ctx = logging.Enrich(ctx, slog.String(logging.Workflow, request.Body.Workflow))
	if request.Body.RunId != nil {
		ctx = runLogContext(ctx, *request.Body.RunId)
	}
	result, err := s.runs.Submit(ctx, fromWireRequest(*request.Body))
	if err == nil {
		logging.Enrich(ctx, slog.String(logging.RunID, result.RunID))
		return wire.SubmitRun202JSONResponse(toWireSubmission(result)), nil
	}
	slog.ErrorContext(ctx, "factory request failed", "error", err)
	if errors.Is(err, ErrInvalidRun) {
		return wire.SubmitRun400JSONResponse{InvalidRequestJSONResponse: wire.InvalidRequestJSONResponse{Error: err.Error()}}, nil
	}
	if errors.Is(err, ErrRunConflict) {
		return wire.SubmitRun409JSONResponse{RunConflictJSONResponse: wire.RunConflictJSONResponse{Error: err.Error()}}, nil
	}
	response := wire.OperationalErrorJSONResponse{Error: "Run submission failed"}
	var saved *SubmissionError
	if errors.As(err, &saved) {
		response.Error = saved.Error()
		response.RunId = optionalString(saved.Submission.RunID)
		response.PlanId = optionalString(saved.Submission.PlanID)
		response.StatusUrl = optionalString(saved.Submission.StatusURL)
	}
	return wire.SubmitRun500JSONResponse{OperationalErrorJSONResponse: response}, nil
}

func (s *restServer) GetRun(ctx context.Context, request wire.GetRunRequestObject) (wire.GetRunResponseObject, error) {
	ctx = runLogContext(ctx, request.Id)
	result, err := s.runs.Status(ctx, request.Id)
	if err == nil {
		return wire.GetRun200JSONResponse(toWireStatus(result)), nil
	}
	slog.ErrorContext(ctx, "factory request failed", "error", err)
	switch {
	case errors.Is(err, ErrInvalidRun):
		return wire.GetRun400JSONResponse{InvalidRequestJSONResponse: wire.InvalidRequestJSONResponse{Error: err.Error()}}, nil
	case errors.Is(err, ErrRunNotFound):
		return wire.GetRun404JSONResponse{RunNotFoundJSONResponse: wire.RunNotFoundJSONResponse{Error: err.Error()}}, nil
	default:
		return wire.GetRun500JSONResponse{OperationalErrorJSONResponse: wire.OperationalErrorJSONResponse{Error: err.Error()}}, nil
	}
}

func (s *restServer) CancelRun(ctx context.Context, request wire.CancelRunRequestObject) (wire.CancelRunResponseObject, error) {
	ctx = runLogContext(ctx, request.Id)
	err := s.runs.Cancel(ctx, request.Id)
	if err == nil {
		return wire.CancelRun202JSONResponse{RunId: request.Id, CancelRequested: true}, nil
	}
	slog.ErrorContext(ctx, "factory request failed", "error", err)
	switch {
	case errors.Is(err, ErrInvalidRun):
		return wire.CancelRun400JSONResponse{InvalidRequestJSONResponse: wire.InvalidRequestJSONResponse{Error: err.Error()}}, nil
	case errors.Is(err, ErrRunNotFound):
		return wire.CancelRun404JSONResponse{RunNotFoundJSONResponse: wire.RunNotFoundJSONResponse{Error: err.Error()}}, nil
	default:
		return wire.CancelRun500JSONResponse{OperationalErrorJSONResponse: wire.OperationalErrorJSONResponse{Error: err.Error()}}, nil
	}
}

func (s *restServer) DownloadArtifact(ctx context.Context, request wire.DownloadArtifactRequestObject) (wire.DownloadArtifactResponseObject, error) {
	ctx = runLogContext(ctx, request.Id)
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
