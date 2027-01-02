package workitems

import (
	"regexp"

	"github.com/google/uuid"

	"github.com/ember-workbench/briquettes/internal/apperr"
)

// ID identifies a Briquettes work item. Blerge
type ID string

var idPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)

// NewID allocates an independent work item identity.
func NewID() ID { return ID(uuid.NewString()) }

// ParseID validates a work item ID at an application boundary.
func ParseID(value string) (ID, error) {
	if !ID(value).Valid() {
		return "", apperr.ErrInvalid
	}
	return ID(value), nil
}

// Valid reports whether the work item ID has the accepted syntax.
func (id ID) Valid() bool { return idPattern.MatchString(string(id)) }

// RequestID scopes creation retries to the authenticated creator.
type RequestID string

var requestIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)

// ParseRequestID checks the caller's creation key.
func ParseRequestID(value string) (RequestID, error) {
	if !RequestID(value).Valid() {
		return "", apperr.ErrInvalid
	}
	return RequestID(value), nil
}

// Valid reports whether the creation key is accepted for retries.
func (id RequestID) Valid() bool { return requestIDPattern.MatchString(string(id)) }

var sessionPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)

// ValidSessionID checks conversation IDs retained in assignments.
func ValidSessionID(session string) bool { return sessionPattern.MatchString(session) }
