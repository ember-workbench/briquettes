// Package api composes REST, A2A, middleware and dashboard HTTP handlers.
package api

import (
	"net/http"

	"github.com/a2aproject/a2a-go/a2asrv"

	"github.com/ember-workbench/briquettes/internal/api/dashboard"
	a2ahandler "github.com/ember-workbench/briquettes/internal/api/handlers/a2a"
	"github.com/ember-workbench/briquettes/internal/api/handlers/middleware"
	"github.com/ember-workbench/briquettes/internal/api/handlers/rest"
	catalogservice "github.com/ember-workbench/briquettes/internal/api/services/catalog"
	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	"github.com/ember-workbench/briquettes/internal/artifact"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

// Config supplies HTTP transport dependencies, public endpoints and service authentication settings.
type Config struct {
	Executions *executionapp.Queries
	Catalog    *catalogservice.Service
	Token      string
	PublicURL  string
	Artifacts  *artifact.Store
	Events     *rest.EventsConfig
}

// NewHandler composes API protocols, dashboard hosting and common middleware.
func NewHandler(executions rest.Executions, config Config) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(http.MethodGet+" "+rest.OpenAPIPath, rest.ServeOpenAPI)
	ui := dashboard.NewHandler()
	mux.Handle(dashboard.RootPattern, ui)
	mux.Handle(dashboard.Path, ui)
	mux.Handle(dashboard.Path+"/", ui)
	mux.Handle(http.MethodGet+" "+dashboard.RepositoriesPath, ui)
	mux.Handle(http.MethodGet+" "+dashboard.RepositoriesRootPath, ui)
	mux.Handle(a2asrv.WellKnownAgentCardPath, a2ahandler.NewAgentCardHandler(config.PublicURL))
	mux.Handle(http.MethodPost+" "+wire.A2APath, a2ahandler.NewHandler(executions))
	mux.Handle("/", rest.NewHandler(executions, rest.Config{Executions: config.Executions, Catalog: config.Catalog, PublicURL: config.PublicURL, Artifacts: config.Artifacts, Events: config.Events}))
	return middleware.LogRequests(middleware.Authorize(config.Token)(mux))
}
