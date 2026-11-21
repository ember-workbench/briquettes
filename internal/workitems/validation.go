package workitems

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const (
	identityExpression = `^[a-zA-Z0-9][a-zA-Z0-9_-]*$`

	summaryLimit  = 16 * 1024
	identityLimit = 128
	// TitleLimit bounds a work-item title in bytes.
	TitleLimit = 16 * 1024
	// DescriptionLimit bounds a work-item description in bytes.
	DescriptionLimit = 1024 * 1024
)

var (
	// ErrInvalid classifies input or agent results that violate application contracts.
	ErrInvalid = errors.New("invalid request")
	// ErrNotFound indicates that the requested work item cannot be found.
	ErrNotFound = errors.New("work item not found")
	// ErrUnavailable indicates that coordination could not service an operation.
	ErrUnavailable  = errors.New("operation unavailable")
	identityPattern = regexp.MustCompile(identityExpression)
)

// ValidID reports whether id meets Briquettes's application identifier syntax and byte limit.
func ValidID(id string) bool { return len(id) <= identityLimit && identityPattern.MatchString(id) }

// ValidateCreation checks required request fields and repository-name syntax.
// It does not resolve the repository; invalid creation inputs wrap ErrInvalid.
func ValidateCreation(s Creation) error {
	if strings.TrimSpace(s.Title) == "" || len(s.Title) > TitleLimit || strings.TrimSpace(s.Description) == "" || len(s.Description) > DescriptionLimit || !ValidID(s.Repository) {
		return fmt.Errorf("title, description, and repository name are required: %w", ErrInvalid)
	}
	return nil
}

// ValidateAttribution requires a reported actor ID and name.
// It does not authenticate the caller or authorize any operation.
func ValidateAttribution(a Attribution) error {
	if strings.TrimSpace(a.ActorID) == "" || strings.TrimSpace(a.ActorName) == "" {
		return fmt.Errorf("caller identity required: %w", ErrInvalid)
	}
	return nil
}

// ValidateSummary requires nonblank text within the application's byte limit.
// Invalid summaries wrap ErrInvalid.
func ValidateSummary(s string) error {
	if strings.TrimSpace(s) == "" || len(s) > summaryLimit {
		return fmt.Errorf("summary must be nonblank and at most %d bytes: %w", summaryLimit, ErrInvalid)
	}
	return nil
}

// ValidateCreate checks the required ticket fields; violations wrap ErrInvalid.
func ValidateCreate(r CreateRequest) error {
	return ValidateCreation(Creation{Title: r.Title, Description: r.Description, Repository: r.Repository})
}

// ValidateSession requires actor attribution and a conversation reference.
// It checks application input completeness without authenticating the caller.
func ValidateSession(a Attribution) error {
	if err := ValidateAttribution(a); err != nil {
		return err
	}
	if !ValidID(a.SessionID) {
		return fmt.Errorf("caller session required: %w", ErrInvalid)
	}
	return nil
}

// ValidateOwner requires complete caller attribution matching the work item's
// recorded foreman actor and conversation. It authorizes against the reported
// identity; authentication of that identity belongs to the transport adapter.
func ValidateOwner(owner Foreman, caller Attribution) error {
	if err := ValidateSession(caller); err != nil {
		return err
	}
	if owner.ActorID != caller.ActorID || owner.SessionID != caller.SessionID {
		return fmt.Errorf("work item belongs to another foreman conversation: %w", ErrInvalid)
	}
	return nil
}
