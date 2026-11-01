package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/ember-workbench/briquettes/internal/api/handlers/internal/respond"
	"github.com/ember-workbench/briquettes/internal/artifact"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

const (
	artifactUploadPattern     = http.MethodPost + " " + wire.ArtifactUploadPath
	artifactUploadReadTimeout = 2 * time.Minute
)

func isArtifactUpload(r *http.Request) bool { return r.Pattern == artifactUploadPattern }

// The generated router selects the operation before its middleware runs.
// Bound reads here, before validation or the streaming strict handler sees bytes.
func artifactUploadBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isArtifactUpload(r) {
			next.ServeHTTP(w, r)
			return
		}
		switch r.Header.Get(respond.ContentTypeHeader) {
		case "application/json", "application/x-ndjson", "text/markdown", "application/octet-stream":
		default:
			respond.Error(r.Context(), w, http.StatusUnsupportedMediaType, fmt.Errorf("unsupported artifact media type"))
			return
		}
		if r.ContentLength > artifact.UploadBodyLimit {
			respond.Error(r.Context(), w, http.StatusRequestEntityTooLarge, fmt.Errorf("artifact exceeds upload limit"))
			return
		}
		controller := http.NewResponseController(w)
		if err := controller.SetReadDeadline(time.Now().Add(artifactUploadReadTimeout)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			respond.Error(r.Context(), w, http.StatusInternalServerError, err)
			return
		}
		defer func() {
			// The response has finished; resetting its deadline is best-effort.
			_ = controller.SetReadDeadline(time.Time{})
		}()
		r.Body = http.MaxBytesReader(w, r.Body, artifact.UploadBodyLimit)
		next.ServeHTTP(w, r)
	})
}

// UploadArtifact streams bounded authenticated upload bytes into the immutable artifact store.
func (s *restServer) UploadArtifact(ctx context.Context, request wire.UploadArtifactRequestObject) (wire.UploadArtifactResponseObject, error) {
	if !stepcontract.ValidID(request.ID) {
		return eventFailure{http.StatusBadRequest, "invalid artifact execution ID"}, nil
	}
	if s.config.Artifacts == nil {
		return eventFailure{http.StatusServiceUnavailable, "artifact storage unavailable"}, nil
	}
	ref, err := s.config.Artifacts.Put(ctx, request.ID, request.ContentType, request.Body)
	if err != nil {
		status := http.StatusInternalServerError
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			status = http.StatusRequestEntityTooLarge
		}
		return eventFailure{status, err.Error()}, nil
	}
	return wire.UploadArtifact200JSONResponse{ID: ref.ID, Digest: ref.Digest, MediaType: ref.MediaType}, nil
}

// VisitUploadArtifactResponse writes the generated artifact-upload error response.
func (f eventFailure) VisitUploadArtifactResponse(w http.ResponseWriter) error { return f.write(w) }
