// Package contracts defines the factory's inputs, outputs, and validation rules.
// It has no dependency on Temporal, HTTP, or a coding harness.
package contracts

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"regexp"
)

var (
	// ErrInvalidJob identifies a submission that fails request or workflow validation.
	ErrInvalidJob = errors.New("invalid job")
	// ErrJobNotFound identifies a job absent from retained Temporal history.
	ErrJobNotFound = errors.New("job not found")
	jobIDPattern   = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
)

// ValidJobID reports whether an identifier is safe for job and workspace addressing.
func ValidJobID(id string) bool {
	return len(id) <= JobIDLengthLimit && jobIDPattern.MatchString(id)
}

// Job locates a repository workflow and supplies only its declared inputs.
type Job struct {
	ID       string            `json:"job_id,omitempty"`
	Workflow string            `json:"workflow,omitempty"`
	Inputs   map[string]string `json:"inputs,omitempty"`
}

// JobStatus exposes persisted execution state, progress, and any final result.
type JobStatus struct {
	ID                string             `json:"job_id"`
	State             string             `json:"state"`
	Error             string             `json:"error,omitempty"`
	ExecutionResult   *ExecutionResult   `json:"execution_result,omitempty"`
	ExecutionProgress *ExecutionProgress `json:"execution_progress,omitempty"`
}

// NewJobID generates the same bounded ID format accepted by both transports.
func NewJobID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(id[:]), nil
}

// Submission acknowledges durable acceptance, not completion of the job.
type Submission struct {
	JobID     string `json:"job_id"`
	StatusURL string `json:"status_url"`
}

// Job states are separate from step outcomes and workflow progress stages.
const (
	JobStateRunning    = "running"
	JobStateCompleted  = "completed"
	JobStateFailed     = "failed"
	JobStateTimedOut   = "timedout"
	JobStateCanceled   = "canceled"
	JobStateTerminated = "terminated"
	JobIDLengthLimit   = 80
)
