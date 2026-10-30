package factoryapi

// Routes shared by handwritten transport composition and clients. Generated
// operation paths are owned by the OpenAPI contract and include BasePath.
const (
	BasePath           = "/api"
	ExecutionsPath     = BasePath + "/executions"
	RepositoriesPath   = BasePath + "/repositories"
	ServiceInfoPath    = BasePath + "/service-info"
	HealthPath         = BasePath + "/health"
	A2APath            = BasePath + "/a2a"
	EventsPath         = BasePath + "/events"
	ArtifactUploadPath = BasePath + "/executions/{id}/artifacts"
)
