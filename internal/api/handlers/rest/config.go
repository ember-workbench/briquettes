// Package rest translates the generated HTTP contract into application calls.
package rest

import (
	"context"

	catalogservice "github.com/ember-workbench/briquettes/internal/api/services/catalog"
	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	"github.com/ember-workbench/briquettes/internal/artifact"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

// Executions supplies the application operations consumed by REST handlers.
type Executions interface {
	Submit(context.Context, executionapp.Request) (executionapp.Submission, error)
	Status(context.Context, string) (executionmodel.Execution, error)
	Cancel(context.Context, string) error
	Health(context.Context) error
}

// Config supplies REST application, artifact and event dependencies.
type Config struct {
	Executions *executionapp.Queries
	Catalog    *catalogservice.Service
	PublicURL  string
	Artifacts  *artifact.Store
	Events     *EventsConfig
}
