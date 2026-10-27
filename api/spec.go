package api

import _ "embed"

// OpenAPI is the checked-in API specification embedded in the binary.
//
//go:embed openapi.yaml
var OpenAPI string
