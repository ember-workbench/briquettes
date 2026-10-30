// Package executions owns API-side submission, status and cancellation behavior.
package executions

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
)

var (
	// ErrExecutionConflict identifies an application execution ID already associated with another plan.
	ErrExecutionConflict = errors.New("execution ID belongs to another plan")
	// ErrInvalidExecution identifies a submission that fails request or workflow validation.
	ErrInvalidExecution = errors.New("invalid job")
	// ErrExecutionNotFound identifies a run absent from retained Temporal events.
	ErrExecutionNotFound = errors.New("job not found")
)

// Request locates a repository workflow and supplies only its declared inputs.
type Request struct {
	RepositoryID string            `json:"repository"`
	ID           string            `json:"execution_id,omitempty"`
	Workflow     string            `json:"workflow,omitempty"`
	Inputs       map[string]string `json:"inputs,omitempty"`
}

// Submission acknowledges durable acceptance, not completion of the job.
type Submission struct {
	ExecutionID string `json:"execution_id"`
	PlanID      string `json:"plan_id"`
}

const identityEntropyBytes = 16

// newExecutionID generates the same bounded ID format accepted by both transports.
func newExecutionID() (string, error) {
	var id [identityEntropyBytes]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(id[:]), nil
}
