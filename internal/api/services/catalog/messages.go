// Package catalog owns configured repository/workflow listing behavior for the API.
package catalog

import (
	"errors"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
)

const (
	// DefaultPageSize is the repository limit when a request omits it.
	DefaultPageSize = 100
	// MaxPageSize bounds one configured-repository page.
	MaxPageSize = 500
)

var (
	// ErrUnavailable identifies missing configured catalog dependencies.
	ErrUnavailable = errors.New("catalog unavailable")
	// ErrNotFound identifies an unconfigured repository.
	ErrNotFound = errors.New("repository not configured")
	// ErrInvalid identifies invalid listing parameters.
	ErrInvalid = errors.New("invalid catalog query")
)

// Filter selects configured repositories after a stable ID cursor.
type Filter struct {
	After string
	Limit int
}

// Repository contains configured metadata independently of recorded executions.
type Repository struct {
	ID, URL, BaseBranch string
	Workflows           []string
}

// Page carries sorted repositories and the next repository ID cursor.
type Page struct {
	Items      []Repository
	NextCursor string
}

// Workflow contains a configured workflow's user-supplied input declarations.
type Workflow struct {
	ID, Template, Description string
	Inputs                    map[string]definition.InputDeclaration
}
