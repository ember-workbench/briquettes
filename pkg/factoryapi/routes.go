package factoryapi

// Routes shared by handwritten transport composition and clients. Generated
// operation paths are owned by the OpenAPI contract and include BasePath.
const (
	BasePath           = "/api"
	JobsPath           = BasePath + "/jobs"
	RepositoriesPath   = BasePath + "/repositories"
	ServiceInfoPath    = BasePath + "/service-info"
	HealthPath         = BasePath + "/health"
	A2APath            = BasePath + "/a2a"
	HistoryIngestPath  = BasePath + "/internal/history/records"
	ArtifactUploadPath = BasePath + "/internal/jobs/{id}/artifacts"
)
