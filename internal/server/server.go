// Package server translates HTTP operations into application operations.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/ember-workbench/briquettes/internal/coordination"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
	"github.com/oapi-codegen/nethttp-middleware"
)

const (
	headerContentType       = "Content-Type"
	errorCodeInvalidRequest = "invalid_request"
	errorCodeNotFound       = "not_found"
	errorCodeUnavailable    = "unavailable"
	invalidRequestMessage   = "Invalid request."
	unavailableMessage      = "Coordination is unavailable."

	bodyLimit       = 1024 * 1024
	healthPath      = "/healthz"
	apiPrefix       = "/api/"
	jsonContentType = "application/json"
)

// Service is the application surface consumed by REST and callbacks.
type Service interface {
	// Submit accepts a work item and returns its application identity.
	Submit(context.Context, workitems.Submission) (string, error)
	// Get returns current or retained completed public state for an application ID.
	Get(context.Context, string) (workitems.WorkItem, error)
	// Notify durably forwards a callback hint without interpreting its result.
	Notify(context.Context, string, coordination.Notification) error
}

type handlers struct{ service Service }

// New builds the REST, callback, and health handler with OpenAPI validation,
// bounded request bodies, and per-request logging correlation. It does not start
// a listener or own the lifetime of service.
func New(service Service) (http.Handler, error) {
	spec, err := briquettesapi.GetSpec()
	if err != nil {
		return nil, err
	}
	spec.Servers = nil
	h := &handlers{service: service}
	strict := briquettesapi.NewStrictHandlerWithOptions(h, nil, briquettesapi.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, _ error) {
			writeError(w, http.StatusBadRequest, errorCodeInvalidRequest, invalidRequestMessage)
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			slog.ErrorContext(r.Context(), "HTTP response failed", logging.Error, err)
			writeError(w, http.StatusServiceUnavailable, errorCodeUnavailable, unavailableMessage)
		},
	})
	api := nethttpmiddleware.OapiRequestValidatorWithOptions(spec, &nethttpmiddleware.Options{ErrorHandler: func(w http.ResponseWriter, _ string, status int) {
		writeError(w, status, errorCodeInvalidRequest, invalidRequestMessage)
	}})(briquettesapi.Handler(strict))
	mux := http.NewServeMux()
	mux.Handle(apiPrefix, api)
	mux.HandleFunc(http.MethodGet+" "+healthPath, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := logging.NewContext(r.Context(), slog.String(logging.RequestID, uuid.NewString()))
		if strings.HasPrefix(r.URL.Path, apiPrefix) && r.Header.Get(headerContentType) == "" && r.Body != nil {
			r.Header.Set(headerContentType, jsonContentType)
		}
		r.Body = http.MaxBytesReader(w, r.Body, bodyLimit)
		mux.ServeHTTP(w, r.WithContext(ctx))
	}), nil
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set(headerContentType, jsonContentType)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(briquettesapi.Error{Code: code, Message: message})
}

func applicationError(err error) briquettesapi.Error {
	switch {
	case errors.Is(err, workitems.ErrInvalid):
		return briquettesapi.Error{Code: errorCodeInvalidRequest, Message: "Invalid request or unavailable agent selection."}
	case errors.Is(err, workitems.ErrNotFound):
		return briquettesapi.Error{Code: errorCodeNotFound, Message: "Work item not found."}
	default:
		return briquettesapi.Error{Code: errorCodeUnavailable, Message: unavailableMessage}
	}
}
