// Package server translates HTTP operations into application operations.
package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/google/uuid"
	nethttpmiddleware "github.com/oapi-codegen/nethttp-middleware"

	"github.com/ember-workbench/briquettes/internal/conversations"
	"github.com/ember-workbench/briquettes/internal/coordination"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

const (
	headerContentType       = "Content-Type"
	errorCodeInvalidRequest = "invalid_request"
	errorCodeNotFound       = "not_found"
	errorCodeUnavailable    = "unavailable"
	invalidRequestMessage   = "Invalid request."
	unavailableMessage      = "Coordination is unavailable."

	bodyLimit       = 1024 * 1024
	mcpBodyLimit    = 2 << 20
	mcpPath         = "/mcp"
	healthPath      = "/healthz"
	apiPrefix       = "/api/"
	jsonContentType = "application/json"

	// A JSON string can encode each input byte as a six-byte Unicode escape.
	jsonEscapeExpansion = 6
	// The envelope also accommodates identifiers and optional question answers.
	// Answers and whitespace share this budget; their size is not unbounded.
	messageEnvelopeOverhead = 64 << 10
	messageBodyLimit        = jsonEscapeExpansion*conversations.TextLimit + messageEnvelopeOverhead
)

// Service is the application surface consumed by REST and status notifications.
type Service interface {
	RecordResponseReady(context.Context, string, coordination.ResponseReady) error
	// FindWorkItems returns all retained work items.
	FindWorkItems(context.Context) ([]workitems.WorkItem, error)
	// GetWorkItem returns current or retained completed public state for an application ID.
	GetWorkItem(context.Context, string) (workitems.WorkItem, error)
}

// Options supplies the HTTP server's separately owned application services and UI.
// Callers retain ownership of these dependencies and their lifetimes.
type Options struct {
	Agent         http.Handler
	Conversations *conversations.Service
	Canceler      WorkCanceler
	UI            http.Handler
	Browser       BrowserAuthentication
	Callback      CallbackVerifier
	Surface       Surface
}

// Surface identifies the network listener that owns an HTTP route.
type Surface uint8

const (
	// OperatorSurface serves browser and operator API requests.
	OperatorSurface Surface = iota + 1
	// MachineSurface serves the authenticated MCP and kagent webhook endpoints.
	MachineSurface
)

type handlers struct {
	service Service
	options Options
}

// New builds the REST and health handler with OpenAPI validation,
// bounded request bodies, and per-request logging correlation. It does not start
// a listener or own the lifetime of service.
func New(service Service, mcpHandler http.Handler, options Options) (http.Handler, error) {
	spec, err := briquettesapi.GetSpec()
	if err != nil {
		return nil, err
	}
	spec.Servers = nil
	h := &handlers{service: service, options: options}
	if h.options.Surface != OperatorSurface && h.options.Surface != MachineSurface {
		return nil, fmt.Errorf("select an operator or machine listener")
	}
	if (h.options.Surface == OperatorSurface && h.options.Browser == nil) ||
		(h.options.Surface == MachineSurface && (h.options.Callback == nil || mcpHandler == nil)) {
		return nil, fmt.Errorf("authentication dependencies are required for the listener")
	}
	strict := briquettesapi.NewStrictHandlerWithOptions(h, nil, briquettesapi.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.URL.Path == agentPath {
				var tooLarge *http.MaxBytesError
				if errors.As(err, &tooLarge) {
					w.WriteHeader(http.StatusRequestEntityTooLarge)
					return
				}
				writeAgentError(w, agentParseErrorCode, "Invalid JSON-RPC request.")
				return
			}
			writeError(w, http.StatusBadRequest, errorCodeInvalidRequest, invalidRequestMessage)
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			slog.ErrorContext(r.Context(), "HTTP response failed", logging.Error, err)
			writeError(w, http.StatusServiceUnavailable, errorCodeUnavailable, unavailableMessage)
		},
	})
	generated := briquettesapi.Handler(strict)
	// The surface-specific middleware establishes the principal before validation.
	validated := nethttpmiddleware.OapiRequestValidatorWithOptions(spec, &nethttpmiddleware.Options{Options: openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc}, ErrorHandler: func(w http.ResponseWriter, _ string, status int) {
		writeError(w, status, errorCodeInvalidRequest, invalidRequestMessage)
	}})(generated)
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A2A's binding owns protocol validation and JSON-RPC errors. Workspace REST
		// retains OpenAPI validation; both use the generated routing and body bounds.
		if r.URL.Path == agentPath {
			generated.ServeHTTP(w, r)
			return
		}
		validated.ServeHTTP(w, r)
	})
	mux := http.NewServeMux()
	if h.options.Surface != MachineSurface {
		mux.Handle(apiPrefix, api)
		mux.Handle(agentCardPath, api)
		if h.options.Browser != nil {
			mux.HandleFunc(signInPath, serveSignIn)
		}
		if h.options.UI != nil {
			mux.Handle("/", h.options.UI)
		}
	}
	if h.options.Surface == OperatorSurface {
		mux.Handle(responsesPath, http.NotFoundHandler())
	} else {
		mux.Handle(http.MethodPost+" "+responsesPath, h.authenticateCallback(api))
		if mcpHandler != nil {
			mux.Handle(mcpPath, mcpHandler)
		}
	}
	mux.HandleFunc(http.MethodGet+" "+healthPath, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := logging.NewContext(r.Context(), slog.String(logging.RequestID, uuid.NewString()))
		r = r.WithContext(ctx)
		if h.options.Surface == OperatorSurface {
			_, route := mux.Handler(r)
			if route == responsesPath || r.URL.Path == mcpPath {
				http.NotFound(w, r)
				return
			}
		}
		request, cancel, authorized := h.authorizeOperator(w, r)
		if !authorized {
			return
		}
		defer cancel()
		r, ctx = request, request.Context()
		if strings.HasPrefix(r.URL.Path, apiPrefix) && r.Header.Get(headerContentType) == "" && r.Body != nil {
			r.Header.Set(headerContentType, jsonContentType)
		}
		limit := int64(bodyLimit)
		if r.Method == http.MethodPost && r.URL.Path == agentPath {
			limit = messageBodyLimit
		}
		if r.URL.Path == mcpPath {
			limit = mcpBodyLimit
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		if r.URL.Path == agentPath && r.Method == http.MethodPost {
			// Consume the complete bounded envelope so trailing whitespace/data cannot
			// evade the budget when the generated decoder stops after its first value.
			body, err := io.ReadAll(r.Body)
			closeErr := r.Body.Close()
			if err != nil {
				var tooLarge *http.MaxBytesError
				if errors.As(err, &tooLarge) {
					w.WriteHeader(http.StatusRequestEntityTooLarge)
					return
				}
				writeAgentError(w, agentParseErrorCode, "Could not read JSON-RPC request.")
				return
			}
			if closeErr != nil {
				slog.WarnContext(ctx, "close agent request body", logging.Error, closeErr)
			}
			if !json.Valid(body) {
				writeAgentError(w, agentParseErrorCode, "Invalid JSON-RPC request.")
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		ctx = context.WithValue(ctx, agentHTTPRequestKey{}, r)
		mux.ServeHTTP(w, r.WithContext(ctx))
	}), nil
}

func (h *handlers) authenticateCallback(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, taskID := r.PathValue("id"), r.PathValue("taskId")
		if !workitems.ValidID(id) || !workitems.ValidID(taskID) || r.URL.ForceQuery || r.URL.RawQuery != "" {
			writeError(w, http.StatusBadRequest, errorCodeInvalidRequest, invalidRequestMessage)
			return
		}
		signedTask, err := h.options.Callback.AuthenticateCallback(r.Context(), r.Header, id, taskID)
		if err != nil {
			writeError(w, http.StatusUnauthorized, unauthorizedCode, "Valid kagent callback credentials are required.")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), webhookKey{}, signedTask)))
	})
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set(headerContentType, jsonContentType)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(briquettesapi.Error{Code: code, Message: message})
}

func applicationError(err error) briquettesapi.Error {
	switch {
	case errors.Is(err, workitems.ErrInvalid):
		return briquettesapi.Error{Code: errorCodeInvalidRequest, Message: "Invalid request."}
	case errors.Is(err, workitems.ErrNotFound):
		return briquettesapi.Error{Code: errorCodeNotFound, Message: "Work item not found."}
	default:
		return briquettesapi.Error{Code: errorCodeUnavailable, Message: unavailableMessage}
	}
}

func logApplicationError(ctx context.Context, err error) {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, workitems.ErrInvalid) || errors.Is(err, workitems.ErrNotFound) {
		return
	}
	slog.ErrorContext(ctx, "HTTP application operation failed", logging.Error, err)
}

// ReceiveResponse acknowledges response availability after recording the event.
// The response text is retrieved independently through the expert's read tool.
func (h *handlers) ReceiveResponse(ctx context.Context, r briquettesapi.ReceiveResponseRequestObject) (briquettesapi.ReceiveResponseResponseObject, error) {
	body, err := json.Marshal(r.Body)
	if err != nil {
		return briquettesapi.ReceiveResponse400JSONResponse{BadRequestJSONResponse: briquettesapi.BadRequestJSONResponse(applicationError(workitems.ErrInvalid))}, nil
	}
	ref, ready, err := kagent.DecodeResponseWebhook(body)
	if err != nil {
		return briquettesapi.ReceiveResponse400JSONResponse{BadRequestJSONResponse: briquettesapi.BadRequestJSONResponse(applicationError(workitems.ErrInvalid))}, nil
	}
	if expected, ok := ctx.Value(webhookKey{}).(string); ok && expected != ref.TaskID {
		return briquettesapi.ReceiveResponse403JSONResponse{ForbiddenJSONResponse: briquettesapi.ForbiddenJSONResponse{Code: forbiddenCode, Message: "Callback task does not match its credential."}}, nil
	}
	if !ready {
		return briquettesapi.ReceiveResponse204Response{}, nil
	}
	err = h.service.RecordResponseReady(ctx, r.ID, coordination.ResponseReady{EventID: fmt.Sprintf("%x", sha256.Sum256(body)), TaskID: r.TaskID, ProviderTaskID: ref.TaskID, SessionID: ref.SessionID})
	switch {
	case errors.Is(err, workitems.ErrNotFound):
		return briquettesapi.ReceiveResponse404JSONResponse{NotFoundJSONResponse: briquettesapi.NotFoundJSONResponse(applicationError(err))}, nil
	case errors.Is(err, workitems.ErrInvalid):
		return briquettesapi.ReceiveResponse400JSONResponse{BadRequestJSONResponse: briquettesapi.BadRequestJSONResponse(applicationError(err))}, nil
	case err != nil:
		logApplicationError(ctx, err)
		return briquettesapi.ReceiveResponse503JSONResponse{UnavailableJSONResponse: briquettesapi.UnavailableJSONResponse(applicationError(err))}, nil
	default:
		return briquettesapi.ReceiveResponse204Response{}, nil
	}
}
