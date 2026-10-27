// Request and response messages for HTTP, A2A, and the submit client.
package api

import (
	"crypto/rand"
	"encoding/hex"
	"errors"

	"github.com/ember-workbench/briquettes/internal/history"
)

var (
	ErrRunConflict = errors.New("run ID belongs to another plan")
	// ErrInvalidRun identifies a submission that fails request or workflow validation.
	ErrInvalidRun = errors.New("invalid job")
	// ErrRunNotFound identifies a run absent from retained Temporal history.
	ErrRunNotFound = errors.New("job not found")
)

// Request locates a repository workflow and supplies only its declared inputs.
type Request struct {
	RepositoryID string            `json:"repository"`
	ID           string            `json:"run_id,omitempty"`
	Workflow     string            `json:"workflow,omitempty"`
	Inputs       map[string]string `json:"inputs,omitempty"`
}

// Status exposes persisted execution state, progress, and any final result.
type Status = history.Run

// Submission acknowledges durable acceptance, not completion of the job.
type Submission struct {
	RunID     string `json:"run_id"`
	PlanID    string `json:"plan_id"`
	StatusURL string `json:"status_url"`
}

// newRunID generates the same bounded ID format accepted by both transports.
func newRunID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(id[:]), nil
}

// Run states are separate from step outcomes and workflow progress stages.
const (
	RunStateRunning    = "running"
	RunStateCompleted  = "completed"
	RunStateFailed     = "failed"
	RunStateTimedOut   = "timed_out"
	RunStateCanceled   = "canceled"
	RunStateTerminated = "terminated"
)
