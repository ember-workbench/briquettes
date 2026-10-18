// Package gitops owns visit checkout preparation, verification, and Git publication recovery.
package gitops

import (
	"fmt"

	"github.com/ember-workbench/briquettes/internal/contracts"
)

// Client implements Git work under a caller-owned workspace lease.
// It does not acquire leases, schedule activities, or publish activity receipts.
type Client struct {
	GitEnv                  []string
	AuthorName, AuthorEmail string
}

const (
	EnvAuthorName  = "GIT_AUTHOR_NAME"
	EnvAuthorEmail = "GIT_AUTHOR_EMAIL"
)

func invalid(format string, args ...any) error {
	return &contracts.GitValidationError{Message: fmt.Sprintf(format, args...)}
}
