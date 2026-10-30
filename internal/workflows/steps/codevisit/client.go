package codevisit

import "fmt"

// Client implements Git work under a caller-owned workspace lease.
// It does not acquire leases, schedule activities, or publish activity receipts.
type Client struct {
	GitEnv                  []string
	AuthorName, AuthorEmail string
}

const (
	// EnvAuthorName names the factory Git author-name environment setting.
	EnvAuthorName = "GIT_AUTHOR_NAME"
	// EnvAuthorEmail names the factory Git author-email environment setting.
	EnvAuthorEmail = "GIT_AUTHOR_EMAIL"
)

func invalid(format string, args ...any) error {
	return &ValidationError{Message: fmt.Sprintf(format, args...)}
}
