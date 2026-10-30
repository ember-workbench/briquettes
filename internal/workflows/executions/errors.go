package executions

import "errors"

var (
	// ErrExecutionConflict identifies an execution ID associated with another plan.
	ErrExecutionConflict = errors.New("execution ID belongs to another plan")
	// ErrInvalidExecution identifies invalid submission data.
	ErrInvalidExecution = errors.New("invalid execution")
	// ErrExecutionNotFound identifies an absent execution.
	ErrExecutionNotFound = errors.New("execution not found")
)
