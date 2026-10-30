package executions

// Progress stages describe execution independently of operation outcomes.
const (
	ProgressStageQueued    = "queued"
	ProgressStageRunning   = "running"
	ProgressStageFailed    = "failed"
	ProgressStageCompleted = "completed"
)

// Progress is a workflow query projection, separate from durable results.
// A running execution can be waiting on a queue, an activity, or a polling timer.
type Progress struct {
	Workflow string `json:"workflow"`
	Digest   string `json:"digest"`
	Step     string `json:"step"`
	Worker   string `json:"worker"`
	Visit    int    `json:"visit"`
	Stage    string `json:"stage"`
}
