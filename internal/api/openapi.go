package api

import (
	"net/http"
	"strings"
	"time"

	spec "github.com/ember-workbench/briquettes/api"
)

const (
	openAPIPath        = "/openapi.yaml"
	openAPIFileName    = "openapi.yaml"
	yamlMediaType      = "application/yaml"
	dispositionHeader  = "Content-Disposition"
	openAPIDisposition = `attachment; filename="openapi.yaml"`
)

func serveOpenAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set(contentTypeHeader, yamlMediaType)
	w.Header().Set(dispositionHeader, openAPIDisposition)
	http.ServeContent(w, r, openAPIFileName, time.Time{}, strings.NewReader(spec.OpenAPI))
}
