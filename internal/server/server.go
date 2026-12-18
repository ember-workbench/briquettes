// Package server translates HTTP operations into application operations.
package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"

	"github.com/getkin/kin-openapi/openapi3filter"
	nethttpmiddleware "github.com/oapi-codegen/nethttp-middleware"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/auth/github"
	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/conversations"
	"github.com/ember-workbench/briquettes/internal/delegations"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

const (
	headerContentType = "Content-Type"
	bodyLimit         = 1024 * 1024
	mcpBodyLimit      = 2 << 20
	mcpPath           = "/mcp"
	healthPath        = "/healthz"
	apiPrefix         = "/api/"
	jsonContentType   = "application/json"

	// A JSON string can encode each input byte as a six-byte Unicode escape.
	jsonEscapeExpansion = 6
	// The envelope also accommodates identifiers and optional question answers.
	// Answers and whitespace share this budget; their size is not unbounded.
	messageEnvelopeOverhead = 64 << 10
	messageBodyLimit        = jsonEscapeExpansion*conversations.TextLimit + messageEnvelopeOverhead
	creationBodyLimit       = jsonEscapeExpansion*(workitems.TitleLimit+workitems.DescriptionLimit) + messageEnvelopeOverhead
	workItemsPath           = "/api/work-items"
	responsesPath           = workItemsPath + "/{id}/delegations/{delegationId}/responses"
)

func workspaceDocument(r *http.Request) bool {
	clean := path.Clean(r.URL.Path)
	const items = "/work-items"
	return (r.Method == http.MethodGet || r.Method == http.MethodHead) && (clean == "/" || clean == items || strings.HasPrefix(clean, items+"/"))
}

// Responses records authenticated provider notifications.
type Responses interface {
	HandleExpertResponseEvent(context.Context, workitems.ID, delegations.ExpertResponseEvent) error
}

// Commands starts work items and requests cancellation.
type Commands interface {
	CreateWorkItem(context.Context, workitems.CreateRequest) (workitems.ID, error)
	CancelWorkItem(context.Context, workitems.ID) error
}

// Queries provides browser work item projections.
type Queries interface {
	FindWorkItems(context.Context) ([]workitems.Detail, error)
	// GetWorkItem returns current or retained completed public state for an application ID.
	GetWorkItem(context.Context, workitems.ID) (workitems.Detail, error)
}

// Conversations provides work item conversation and task reads.
type Conversations interface {
	List(context.Context, workitems.ID) (conversations.Collection, error)
	Get(ctx context.Context, contextID conversations.ContextID, token string, itemID workitems.ID) (conversations.Detail, error)
	GetTaskView(ctx context.Context, contextID conversations.ContextID, taskID string, itemID workitems.ID) (conversations.TaskView, error)
}

// Catalog lists repositories available for work item creation.
type Catalog interface {
	ListRepositories() []config.RepositoryOption
}

// Options supplies the HTTP server's separately owned application services and UI.
// Callers retain ownership of these dependencies and their lifetimes.
type Options struct {
	Commands      Commands
	Queries       Queries
	Catalog       Catalog
	Responses     Responses
	Agent         http.Handler
	Conversations Conversations
	UI            http.Handler
	Browser       BrowserAuthentication
	Callback      CallbackVerifier
	Surface       Surface
}

// Surface identifies the network listener that owns an HTTP route.
type Surface uint8

const (
	// BrowserSurface serves the workspace and its authenticated API.
	BrowserSurface Surface = iota + 1
	// MachineSurface serves the authenticated MCP and kagent webhook endpoints.
	MachineSurface
)

type handlers struct {
	options Options
}

// New builds the REST and health handler with OpenAPI validation,
// bounded request bodies, and per-request logging correlation. It does not start
// a listener or own its dependencies.
func New(mcpHandler http.Handler, options Options) (http.Handler, error) {
	spec, err := briquettesapi.GetSpec()
	if err != nil {
		return nil, err
	}
	spec.Servers = nil
	h := &handlers{options: options}
	if h.options.Surface != BrowserSurface && h.options.Surface != MachineSurface {
		return nil, fmt.Errorf("select a browser or machine listener")
	}
	if options.Surface == BrowserSurface && (options.Commands == nil || options.Queries == nil) {
		return nil, fmt.Errorf("work item commands and queries are required for the browser listener")
	}
	if (h.options.Surface == BrowserSurface && h.options.Browser == nil) ||
		(h.options.Surface == MachineSurface && (h.options.Callback == nil || h.options.Responses == nil || mcpHandler == nil)) {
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
		ResponseErrorHandlerFunc: writeResponseError,
	})
	generated := briquettesapi.Handler(strict)
	// The surface-specific middleware establishes the principal before validation.
	validated := nethttpmiddleware.OapiRequestValidatorWithOptions(spec, &nethttpmiddleware.Options{Options: openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc}, ErrorHandler: func(w http.ResponseWriter, _ string, status int) {
		writeError(w, status, errorCodeInvalidRequest, invalidRequestMessage)
	}})(generated)
	api := limitRequestBody(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The generated handlers need the original request for OAuth cookies and A2A streaming.
		r = r.WithContext(context.WithValue(r.Context(), originalRequestKey{}, r))
		// A2A's binding owns protocol validation and JSON-RPC errors. Workspace REST
		// retains OpenAPI validation; both use the generated routing and body bounds.
		if r.URL.Path == agentPath {
			generated.ServeHTTP(w, r)
			return
		}
		validated.ServeHTTP(w, r)
	}))
	mux := http.NewServeMux()
	mux.HandleFunc(http.MethodGet+" "+healthPath, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	switch options.Surface {
	case BrowserSurface:
		mux.Handle(apiPrefix, h.browserSession(api))
		mux.Handle(loginPath, publicPage(api))
		mux.Handle(github.CallbackPath, publicPage(api))
		mux.Handle(agentCardPath, publicPage(api))
		mux.Handle(signInPath, publicPage(http.HandlerFunc(serveSignIn)))
		// Keep machine routes out of both the browser API and the SPA fallback.
		mux.Handle(responsesPath, http.NotFoundHandler())
		mux.Handle(mcpPath, http.NotFoundHandler())
		if options.UI != nil {
			workspace := h.browserSession(options.UI)
			mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
				if workspaceDocument(r) {
					workspace.ServeHTTP(w, r)
					return
				}
				options.UI.ServeHTTP(w, r)
			})
		}
	case MachineSurface:
		mux.Handle(http.MethodPost+" "+responsesPath, h.authenticateCallback(api))
		// mcpserver.New already wraps its transport with auth.ProtectAgent.
		mux.Handle(mcpPath, limitRequestBody(mcpHandler))
	}
	return requestLogging(mux), nil
}

// ListRepositories returns the repository choices for work-item creation.
func (h *handlers) ListRepositories(ctx context.Context, _ briquettesapi.ListRepositoriesRequestObject) (briquettesapi.ListRepositoriesResponseObject, error) {
	if h.options.Catalog == nil {
		return nil, apperr.ErrUnavailable
	}
	items := h.options.Catalog.ListRepositories()
	result := briquettesapi.ListRepositories200JSONResponse{
		Repositories: make([]briquettesapi.RepositoryOption, len(items)),
	}
	for i, item := range items {
		result.Repositories[i] = briquettesapi.RepositoryOption(item)
	}

	return result, nil
}

// optional preserves omission of unset values in generated responses.
func optional[T comparable](value T) *T {
	var zero T
	if value == zero {
		return nil
	}
	return &value
}
