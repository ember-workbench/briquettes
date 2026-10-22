package api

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
	"github.com/ember-workbench/briquettes/internal/history"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
	requestvalidator "github.com/oapi-codegen/nethttp-middleware"
)

const (
	requestBodyLimit    = 1 << 20
	jsonMediaType       = "application/json"
	contentTypeHeader   = "Content-Type"
	jobsPath            = "/jobs"
	exactRootPattern    = http.MethodGet + " /{$}"
	schemaMaxItemsField = "maxItems"
)

// exactRootMux adapts generated prefix-style root registration to an exact root.
type exactRootMux struct{ *http.ServeMux }

func (m exactRootMux) HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request)) {
	if pattern == http.MethodGet+" /" {
		pattern = exactRootPattern
	}
	m.ServeMux.HandleFunc(pattern, handler)
}

func newRESTHandler(jobs Jobs, config Config) http.Handler {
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
			if r.URL.Path == historyIngestPath && errors.As(err, &schemaErr) && schemaErr.SchemaField == schemaMaxItemsField {
				status = http.StatusRequestEntityTooLarge
			}
			writeError(ctx, w, status, fmt.Errorf("invalid request: %w", err))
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
	uploadSpec.Paths.Value("/internal/jobs/{id}/artifacts").Post.Security = &noSecurity
	uploadValidate := requestvalidator.OapiRequestValidatorWithOptions(uploadSpec, &requestvalidator.Options{
		Options: openapi3filter.Options{ExcludeRequestBody: true},
		ErrorHandlerWithOpts: func(ctx context.Context, err error, w http.ResponseWriter, r *http.Request, _ requestvalidator.ErrorHandlerOpts) {
			writeError(ctx, w, http.StatusBadRequest, err)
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
	strict := wire.NewStrictHandlerWithOptions(&restServer{jobs: jobs, config: config}, nil, wire.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			writeError(r.Context(), w, http.StatusBadRequest, err)
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			slog.ErrorContext(r.Context(), "write HTTP response", "error", err)
			if response, ok := w.(*statusWriter); ok && response.wrote {
				// Headers are committed. Abort so clients detect an incomplete
				// stream instead of accepting a partial artifact with JSON appended.
				panic(http.ErrAbortHandler)
			}
			writeError(r.Context(), w, http.StatusInternalServerError, err)
		},
	})
	handler := wire.HandlerWithOptions(strict, wire.StdHTTPServerOptions{
		BaseRouter: exactRootMux{http.NewServeMux()},
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			writeError(r.Context(), w, http.StatusBadRequest, err)
		},
		Middlewares: []wire.MiddlewareFunc{routeValidate, artifactUploadBody, requestCompatibility},
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response, ok := w.(*statusWriter)
		if !ok {
			response = &statusWriter{ResponseWriter: w, status: http.StatusOK}
		}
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
		if r.Method != http.MethodPost || (r.URL.Path != jobsPath && r.URL.Path != historyIngestPath) {
			next.ServeHTTP(w, r)
			return
		}
		limit := int64(requestBodyLimit)
		if r.URL.Path == historyIngestPath {
			limit = history.HTTPBodyLimit
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
		var body json.RawMessage
		if err := decoder.Decode(&body); err != nil {
			status := http.StatusBadRequest
			var tooLarge *http.MaxBytesError
			if r.URL.Path == historyIngestPath && errors.As(err, &tooLarge) {
				status = http.StatusRequestEntityTooLarge
			}
			writeError(r.Context(), w, status, err)
			return
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			status := http.StatusBadRequest
			var tooLarge *http.MaxBytesError
			if r.URL.Path == historyIngestPath && errors.As(err, &tooLarge) {
				status = http.StatusRequestEntityTooLarge
			}
			writeError(r.Context(), w, status, fmt.Errorf("expected one JSON value"))
			return
		}
		request := r.Clone(r.Context())
		if r.URL.Path == jobsPath {
			request.Header.Set(contentTypeHeader, jsonMediaType)
		}
		request.Body = io.NopCloser(bytes.NewReader(body))
		request.ContentLength = int64(len(body))
		next.ServeHTTP(w, request)
	})
}
