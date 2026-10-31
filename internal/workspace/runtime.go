package workspace

// RuntimeFile advertises a worker process lifetime to its transfer helper.
const RuntimeFile = ".worker.json"

// Target is physical placement metadata, separate from logical invocation identity.
type Target struct {
	ID         string `json:"id"`
	Queue      string `json:"queue"`
	Endpoint   string `json:"endpoint"`
	Generation string `json:"generation"`
}

// Runtime contains public placement information only, never deployment credentials.
type Runtime struct {
	Target   Target `json:"target"`
	WorkerID string `json:"worker_id"`
	Revision string `json:"revision"`
	Group    string `json:"group"`
}
