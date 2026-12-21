// Package apperr defines the error categories shared by application services and transports.
package apperr

import "errors"

var (
	// ErrConflict indicates that a resource changed or a domain constraint prevents a change.
	ErrConflict = errors.New("resource conflict")
	// ErrInvalid indicates input or an agent result that violates the application contract.
	ErrInvalid = errors.New("invalid request")
	// ErrNotFound indicates that the requested resource could not be found.
	ErrNotFound = errors.New("resource not found")
	// ErrUnavailable indicates that an operation could not be serviced.
	ErrUnavailable = errors.New("operation unavailable")
)
