// Package executions owns API-side submission, status and cancellation behavior.
package executions

import (
	"crypto/rand"
	"encoding/hex"

	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

var (
	// ErrExecutionConflict identifies an application execution ID already associated with another plan.
	ErrExecutionConflict = executionmodel.ErrExecutionConflict
	// ErrInvalidExecution identifies a submission that fails request or workflow validation.
	ErrInvalidExecution = executionmodel.ErrInvalidExecution
	// ErrExecutionNotFound identifies an execution absent from retained state or the execution engine.
	ErrExecutionNotFound = executionmodel.ErrExecutionNotFound
)

// Request locates a repository workflow and supplies only its declared inputs.
type Request struct {
	RepositoryID string            `json:"repository"`
	ID           string            `json:"execution_id,omitempty"`
	Workflow     string            `json:"workflow,omitempty"`
	Inputs       map[string]string `json:"inputs,omitempty"`
}

// Submission acknowledges durable acceptance, not completion of the execution.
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
