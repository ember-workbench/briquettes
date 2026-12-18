package delegations

import (
	"regexp"

	"github.com/google/uuid"

	"github.com/ember-workbench/briquettes/internal/apperr"
)

// ID identifies a Briquettes delegation.
type ID string

var idPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)

// NewID allocates an independent delegation identity.
func NewID() ID { return ID(uuid.NewString()) }

// ParseID validates a delegation ID at an application boundary.
func ParseID(value string) (ID, error) {
	if !ID(value).Valid() {
		return "", apperr.ErrInvalid
	}
	return ID(value), nil
}

// Valid reports whether the delegation ID has the accepted syntax.
func (id ID) Valid() bool { return idPattern.MatchString(string(id)) }
