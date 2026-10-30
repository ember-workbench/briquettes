package rest

import (
	"net/http"
	"strings"
	"time"

	spec "github.com/ember-workbench/briquettes/api"
	"github.com/ember-workbench/briquettes/internal/api/handlers/internal/respond"
)

const (
	// OpenAPIPath serves the checked-in REST contract.
	OpenAPIPath        = "/openapi.yaml"
	openAPIFileName    = "openapi.yaml"
	yamlMediaType      = "application/yaml"
	dispositionHeader  = "Content-Disposition"
	openAPIDisposition = `attachment; filename="openapi.yaml"`
)

// ServeOpenAPI downloads the checked-in contract.
func ServeOpenAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set(respond.ContentTypeHeader, yamlMediaType)
	w.Header().Set(dispositionHeader, openAPIDisposition)
	http.ServeContent(w, r, openAPIFileName, time.Time{}, strings.NewReader(spec.OpenAPI))
}
