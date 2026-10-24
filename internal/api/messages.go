// Request and response messages for HTTP, A2A, and the submit client.
package api

import (
	"crypto/rand"
	"encoding/hex"
	"errors"

	"github.com/ember-workbench/briquettes/internal/execution"
)

var (
	// ErrInvalidJob identifies a submission that fails request or workflow validation.
	ErrInvalidJob = errors.New("invalid job")
	// ErrJobNotFound identifies a job absent from retained Temporal history.
	ErrJobNotFound = errors.New("job not found")
)

// Request locates a repository workflow and supplies only its declared inputs.
type Request struct {
	RepositoryID string            `json:"repository"`
	ID           string            `json:"job_id,omitempty"`
	Workflow     string            `json:"workflow,omitempty"`
	Inputs       map[string]string `json:"inputs,omitempty"`
}

// Status exposes persisted execution state, progress, and any final result.
type Status struct {
	ID                string              `json:"job_id"`
	State             string              `json:"state"`
	Error             string              `json:"error,omitempty"`
	ExecutionResult   *execution.Result   `json:"execution_result,omitempty"`
	ExecutionProgress *execution.Progress `json:"execution_progress,omitempty"`
}

// Submission acknowledges durable acceptance, not completion of the job.
type Submission struct {
	JobID     string `json:"job_id"`
	StatusURL string `json:"status_url"`
}

// newJobID generates the same bounded ID format accepted by both transports.
func newJobID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(id[:]), nil
}

// Job states are separate from step outcomes and workflow progress stages.
const (
	JobStateRunning    = "running"
	JobStateCompleted  = "completed"
	JobStateFailed     = "failed"
	JobStateTimedOut   = "timedout"
	JobStateCanceled   = "canceled"
	JobStateTerminated = "terminated"
)
