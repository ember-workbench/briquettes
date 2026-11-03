package rest

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	"github.com/ember-workbench/briquettes/internal/buildinfo"
	"github.com/ember-workbench/briquettes/internal/logging"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

const (
	healthTimeout           = 3 * time.Second
	serviceName             = "software-factory"
	submitDescription       = http.MethodPost + " " + wire.ExecutionsPath
	a2aDescription          = http.MethodPost + " " + wire.A2APath
	attachmentPrefix        = "attachment; filename="
	artifactNotFoundMessage = "404 page not found"
)

type restServer struct {
	executions Executions
	config     Config
}

var _ wire.StrictServerInterface = (*restServer)(nil)

// GetServiceInfo returns the service's public endpoint metadata.
func (s *restServer) GetServiceInfo(context.Context, wire.GetServiceInfoRequestObject) (wire.GetServiceInfoResponseObject, error) {
	spec, err := wire.GetSpec()
	if err != nil {
		return nil, err
	}
	build := buildinfo.Current()
	return wire.GetServiceInfo200JSONResponse{Service: serviceName, Submit: submitDescription, A2A: a2aDescription, Version: build.Version, Revision: build.Revision, Modified: build.Modified, ContractVersion: spec.Info.Version}, nil
}

// GetHealth checks the execution backend's connectivity.
func (s *restServer) GetHealth(ctx context.Context, _ wire.GetHealthRequestObject) (wire.GetHealthResponseObject, error) {
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	if s.executions.Health(ctx) != nil {
		return wire.GetHealth503JSONResponse{Ok: false}, nil
	}
	return wire.GetHealth200JSONResponse{Ok: true}, nil
}

// SubmitExecution translates the REST request and acknowledges durable execution acceptance.
func (s *restServer) SubmitExecution(ctx context.Context, request wire.SubmitExecutionRequestObject) (wire.SubmitExecutionResponseObject, error) {
	ctx = logging.Enrich(ctx, slog.String(logging.Workflow, request.Body.Workflow))
	if request.Body.ExecutionID != nil {
		ctx = executionLogContext(ctx, *request.Body.ExecutionID)
	}
	result, err := s.executions.Submit(ctx, fromWireRequest(*request.Body))
	if err == nil {
		logging.Enrich(ctx, slog.String(logging.ExecutionID, result.ExecutionID))
		return wire.SubmitExecution202JSONResponse(toWireSubmission(result)), nil
	}
	slog.ErrorContext(ctx, "factory request failed", "error", err)
	if errors.Is(err, executionapp.ErrInvalidExecution) {
		return wire.SubmitExecution400JSONResponse{Error: err.Error()}, nil
	}
	if errors.Is(err, executionapp.ErrExecutionConflict) {
		return wire.SubmitExecution409JSONResponse{Error: err.Error()}, nil
	}
	response := wire.OperationalErrorJSONResponse{Error: "Execution submission failed"}
	var saved *executionapp.SubmissionError
	if errors.As(err, &saved) {
		response.Error = saved.Error()
		response.ExecutionID = optionalString(saved.Submission.ExecutionID)
		response.PlanID = optionalString(saved.Submission.PlanID)
		response.StatusURL = optionalString(statusURL(saved.Submission.ExecutionID))
	}
	return wire.SubmitExecution500JSONResponse{OperationalErrorJSONResponse: response}, nil
}

// GetExecution returns current application execution status through generated wire types.
func (s *restServer) GetExecution(ctx context.Context, request wire.GetExecutionRequestObject) (wire.GetExecutionResponseObject, error) {
	ctx = executionLogContext(ctx, request.ID)
	result, err := s.executions.Status(ctx, request.ID)
	if err == nil {
		return wire.GetExecution200JSONResponse(toWireStatus(result)), nil
	}
	slog.ErrorContext(ctx, "factory request failed", "error", err)
	switch {
	case errors.Is(err, executionapp.ErrInvalidExecution):
		return wire.GetExecution400JSONResponse{Error: err.Error()}, nil
	case errors.Is(err, executionapp.ErrExecutionNotFound):
		return wire.GetExecution404JSONResponse{Error: err.Error()}, nil
	default:
		return wire.GetExecution500JSONResponse{Error: err.Error()}, nil
	}
}

// CancelExecution requests cooperative cancellation through the application service.
func (s *restServer) CancelExecution(ctx context.Context, request wire.CancelExecutionRequestObject) (wire.CancelExecutionResponseObject, error) {
	ctx = executionLogContext(ctx, request.ID)
	err := s.executions.Cancel(ctx, request.ID)
	if err == nil {
		return wire.CancelExecution202JSONResponse{ExecutionID: request.ID, CancelRequested: true}, nil
	}
	slog.ErrorContext(ctx, "factory request failed", "error", err)
	switch {
	case errors.Is(err, executionapp.ErrInvalidExecution):
		return wire.CancelExecution400JSONResponse{Error: err.Error()}, nil
	case errors.Is(err, executionapp.ErrExecutionNotFound):
		return wire.CancelExecution404JSONResponse{Error: err.Error()}, nil
	default:
		return wire.CancelExecution500JSONResponse{Error: err.Error()}, nil
	}
}

// DownloadArtifact opens immutable artifact bytes for streaming to the client.
func (s *restServer) DownloadArtifact(ctx context.Context, request wire.DownloadArtifactRequestObject) (wire.DownloadArtifactResponseObject, error) {
	ctx = executionLogContext(ctx, request.ID)
	if !stepcontract.ValidID(request.ID) || s.config.Artifacts == nil {
		return artifactNotFound{}, nil
	}
	ref, err := s.config.Artifacts.Reference(request.ID, request.File)
	if err != nil {
		return artifactNotFound{}, nil
	}
	reader, err := s.config.Artifacts.Open(ctx, request.ID, ref)
	if err != nil {
		return wire.DownloadArtifact500JSONResponse{Error: "artifact unavailable"}, nil
	}
	disposition := attachmentPrefix + request.File
	return wire.DownloadArtifact200AsteriskResponse{Body: reader, ContentType: ref.MediaType, Headers: wire.DownloadArtifact200ResponseHeaders{ContentDisposition: &disposition}}, nil
}

// artifactNotFound preserves net/http's existing plain-text error and headers.
type artifactNotFound struct{}

// VisitDownloadArtifactResponse writes a generated artifact-download error response.
func (artifactNotFound) VisitDownloadArtifactResponse(w http.ResponseWriter) error {
	http.Error(w, artifactNotFoundMessage, http.StatusNotFound)
	return nil
}
