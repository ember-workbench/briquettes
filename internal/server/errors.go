package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

const (
	workItemNotFoundMessage   = "Work item not found."
	resourceNotFoundMessage   = "Resource not found."
	errorCodeCreationConflict = "creation_conflict"
	errorCodeInvalidRequest   = "invalid_request"
	errorCodeNotFound         = "not_found"
	errorCodeUnavailable      = "unavailable"
	invalidRequestMessage     = "Invalid request."
	unavailableMessage        = "Coordination is unavailable."
)

// writeResponseError handles application and encoding errors from the strict OpenAPI handler.
func writeResponseError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, apperr.ErrConflict):
		writeError(w, http.StatusConflict, "resource_conflict", "The resource changed or the requested change conflicts with its current state.")
	case errors.Is(err, apperr.ErrInvalid):
		writeError(w, http.StatusBadRequest, errorCodeInvalidRequest, invalidRequestMessage)
	case errors.Is(err, apperr.ErrNotFound):
		writeError(w, http.StatusNotFound, errorCodeNotFound, resourceNotFoundMessage)
	default:
		if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			slog.ErrorContext(r.Context(), "HTTP response failed", logging.Error, err)
		}
		writeError(w, http.StatusServiceUnavailable, errorCodeUnavailable, unavailableMessage)
	}
}

// writeValidationError answers a request that the OpenAPI validator rejects. The validator
// uses 404 for a path that the contract does not have.
func writeValidationError(w http.ResponseWriter, status int) {
	if status == http.StatusNotFound {
		writeError(w, status, errorCodeNotFound, resourceNotFoundMessage)
		return
	}
	writeError(w, status, errorCodeInvalidRequest, invalidRequestMessage)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set(headerContentType, jsonContentType)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(briquettesapi.Error{Code: code, Message: message})
}
