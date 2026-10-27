package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/execution"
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
		switch r.Header.Get(contentTypeHeader) {
		case "application/json", "application/x-ndjson", "text/markdown", "application/octet-stream":
		default:
			writeError(r.Context(), w, http.StatusUnsupportedMediaType, fmt.Errorf("unsupported artifact media type"))
			return
		}
		if r.ContentLength > artifact.UploadBodyLimit {
			writeError(r.Context(), w, http.StatusRequestEntityTooLarge, fmt.Errorf("artifact exceeds upload limit"))
			return
		}
		controller := http.NewResponseController(w)
		if err := controller.SetReadDeadline(time.Now().Add(artifactUploadReadTimeout)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			writeError(r.Context(), w, http.StatusInternalServerError, err)
			return
		}
		defer controller.SetReadDeadline(time.Time{})
		r.Body = http.MaxBytesReader(w, r.Body, artifact.UploadBodyLimit)
		next.ServeHTTP(w, r)
	})
}
func (s *restServer) UploadArtifact(ctx context.Context, request wire.UploadArtifactRequestObject) (wire.UploadArtifactResponseObject, error) {
	if !execution.ValidID(request.Id) {
		return historyFailure{http.StatusBadRequest, "invalid artifact run ID"}, nil
	}
	if s.config.Artifacts == nil {
		return historyFailure{http.StatusServiceUnavailable, "artifact storage unavailable"}, nil
	}
	ref, err := s.config.Artifacts.Put(ctx, request.Id, request.ContentType, request.Body)
	if err != nil {
		status := http.StatusInternalServerError
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			status = http.StatusRequestEntityTooLarge
		}
		return historyFailure{status, err.Error()}, nil
	}
	return wire.UploadArtifact200JSONResponse{Id: ref.ID, Digest: ref.Digest, MediaType: ref.MediaType}, nil
}
func (f historyFailure) VisitUploadArtifactResponse(w http.ResponseWriter) error { return f.write(w) }
