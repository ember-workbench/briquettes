package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
	requestvalidator "github.com/oapi-codegen/nethttp-middleware"
)

const (
	requestBodyLimit  = 1 << 20
	jsonMediaType     = "application/json"
	contentTypeHeader = "Content-Type"
	jobsPath          = "/jobs"
	exactRootPattern  = http.MethodGet + " /{$}"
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
	// The deployed origin is configuration, not a restriction in the contract.
	spec.Servers = nil
	validate := requestvalidator.OapiRequestValidatorWithOptions(spec, &requestvalidator.Options{
		ErrorHandlerWithOpts: func(_ context.Context, err error, w http.ResponseWriter, _ *http.Request, _ requestvalidator.ErrorHandlerOpts) {
			writeError(w, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err))
		},
	})
	strict := wire.NewStrictHandlerWithOptions(&restServer{jobs: jobs, config: config}, nil, wire.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) { writeError(w, http.StatusBadRequest, err) },
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			writeError(w, http.StatusInternalServerError, err)
		},
	})
	return wire.HandlerWithOptions(strict, wire.StdHTTPServerOptions{
		BaseRouter:       exactRootMux{http.NewServeMux()},
		ErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) { writeError(w, http.StatusBadRequest, err) },
		Middlewares:      []wire.MiddlewareFunc{validate, requestCompatibility},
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
		if r.Method != http.MethodPost || r.URL.Path != jobsPath {
			next.ServeHTTP(w, r)
			return
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, requestBodyLimit))
		var body json.RawMessage
		if err := decoder.Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			writeError(w, http.StatusBadRequest, fmt.Errorf("expected one JSON value"))
			return
		}
		request := r.Clone(r.Context())
		request.Header.Set(contentTypeHeader, jsonMediaType)
		request.Body = io.NopCloser(bytes.NewReader(body))
		request.ContentLength = int64(len(body))
		next.ServeHTTP(w, request)
	})
}
