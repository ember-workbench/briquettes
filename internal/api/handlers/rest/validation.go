package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	requestvalidator "github.com/oapi-codegen/nethttp-middleware"

	"github.com/ember-workbench/briquettes/internal/api/handlers/internal/respond"
	"github.com/ember-workbench/briquettes/internal/events"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

const (
	requestBodyLimit    = 1 << 20
	executionsPath      = wire.ExecutionsPath
	serviceInfoPath     = wire.ServiceInfoPath
	schemaMaxItemsField = "maxItems"
)

// NewHandler constructs the generated REST adapter and request validation.
func NewHandler(executions Executions, config Config) http.Handler {
	spec, err := wire.GetSpec()
	if err != nil {
		panic(fmt.Errorf("load embedded REST contract: %w", err))
	}
	if err := spec.Validate(context.Background()); err != nil {
		panic(fmt.Errorf("validate embedded REST contract: %w", err))
	}
	// Authentication belongs to the common HTTP boundary. kin-openapi buffers
	// request bodies before its security callback, including unused GET bodies.
	// Keep the validated contract intact on disk and clear security only on this
	// private validation copy so schema validation never duplicates authentication.
	spec.Security = nil
	for _, path := range spec.Paths.Map() {
		for _, operation := range path.Operations() {
			operation.Security = nil
		}
	}
	// The deployed origin is configuration, not a restriction in the contract.
	spec.Servers = nil
	validate := requestvalidator.OapiRequestValidatorWithOptions(spec, &requestvalidator.Options{
		ErrorHandlerWithOpts: func(ctx context.Context, err error, w http.ResponseWriter, r *http.Request, _ requestvalidator.ErrorHandlerOpts) {
			status := http.StatusBadRequest
			var schemaErr *openapi3.SchemaError
			if r.URL.Path == eventsPath && errors.As(err, &schemaErr) && schemaErr.SchemaField == schemaMaxItemsField {
				status = http.StatusRequestEntityTooLarge
			}
			respond.Error(ctx, w, status, fmt.Errorf("invalid request: %w", err))
		},
	})
	// Upload path/header validation excludes its streaming body. The common
	// HTTP boundary authenticates this independent validation copy as well.
	uploadSpec, err := wire.GetSpec()
	if err != nil {
		panic(err)
	}
	uploadSpec.Servers = nil
	noSecurity := openapi3.SecurityRequirements{}
	uploadSpec.Paths.Value(wire.ArtifactUploadPath).Post.Security = &noSecurity
	uploadValidate := requestvalidator.OapiRequestValidatorWithOptions(uploadSpec, &requestvalidator.Options{
		Options: openapi3filter.Options{ExcludeRequestBody: true},
		ErrorHandlerWithOpts: func(ctx context.Context, err error, w http.ResponseWriter, r *http.Request, _ requestvalidator.ErrorHandlerOpts) {
			respond.Error(ctx, w, http.StatusBadRequest, err)
		},
	})
	routeValidate := func(next http.Handler) http.Handler {
		jsonHandler, uploadHandler := validate(next), uploadValidate(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isArtifactUpload(r) {
				uploadHandler.ServeHTTP(w, r)
			} else {
				jsonHandler.ServeHTTP(w, r)
			}
		})
	}
	strict := wire.NewStrictHandlerWithOptions(&restServer{executions: executions, config: config}, nil, wire.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			respond.Error(r.Context(), w, http.StatusBadRequest, err)
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			slog.ErrorContext(r.Context(), "write HTTP response", "error", err)
			if response, ok := w.(*respond.Writer); ok && response.Committed() {
				// Headers are committed. Abort so clients detect an incomplete
				// stream instead of accepting a partial artifact with JSON appended.
				panic(http.ErrAbortHandler)
			}
			respond.Error(r.Context(), w, http.StatusInternalServerError, err)
		},
	})
	handler := wire.HandlerWithOptions(strict, wire.StdHTTPServerOptions{
		BaseRouter: http.NewServeMux(),
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			respond.Error(r.Context(), w, http.StatusBadRequest, err)
		},
		Middlewares: []wire.MiddlewareFunc{routeValidate, artifactUploadBody, requestCompatibility},
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := respond.Track(w)
		handler.ServeHTTP(response, r)
	})
}

func requestCompatibility(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			// ServeMux selects GET for HEAD; validate against that same operation.
			request := r.Clone(r.Context())
			request.Method = http.MethodGet
			next.ServeHTTP(w, request)
			return
		}
		if r.Method != http.MethodPost || (r.URL.Path != executionsPath && r.URL.Path != eventsPath) {
			next.ServeHTTP(w, r)
			return
		}
		limit := int64(requestBodyLimit)
		if r.URL.Path == eventsPath {
			limit = events.HTTPBodyLimit
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
		var body json.RawMessage
		if err := decoder.Decode(&body); err != nil {
			status := http.StatusBadRequest
			var tooLarge *http.MaxBytesError
			if r.URL.Path == eventsPath && errors.As(err, &tooLarge) {
				status = http.StatusRequestEntityTooLarge
			}
			respond.Error(r.Context(), w, status, err)
			return
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			status := http.StatusBadRequest
			var tooLarge *http.MaxBytesError
			if r.URL.Path == eventsPath && errors.As(err, &tooLarge) {
				status = http.StatusRequestEntityTooLarge
			}
			respond.Error(r.Context(), w, status, fmt.Errorf("expected one JSON value"))
			return
		}
		request := r.Clone(r.Context())
		if r.URL.Path == executionsPath {
			request.Header.Set(respond.ContentTypeHeader, respond.JSONMediaType)
		}
		request.Body = io.NopCloser(bytes.NewReader(body))
		request.ContentLength = int64(len(body))
		next.ServeHTTP(w, request)
	})
}
