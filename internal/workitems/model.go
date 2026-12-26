// Package workitems defines Briquettes's application model, independent of execution providers.
package workitems

import (
	"fmt"
	"strings"

	"github.com/ember-workbench/briquettes/internal/apperr"
)

// CompleteRequest supplies a summary for the current conversation's work item.
type CompleteRequest struct {
	Summary string
}

// Status is the saved lifecycle state of a work item.
type Status string

const (
	// StatusPending identifies an item waiting for its Foreman to accept the opening message.
	StatusPending Status = "pending"
	// StatusFailed identifies an item whose Foreman startup ended without acceptance.
	StatusFailed Status = "failed"
	// StatusOpen identifies a work item still being coordinated.
	StatusOpen Status = "open"
	// StatusCompleted identifies an item explicitly completed by its Foreman or a Workspace user.
	StatusCompleted Status = "completed"
	// StatusCanceled identifies an item whose coordination was canceled.
	StatusCanceled Status = "canceled"
)

// StatusReason describes the saved startup outcome, independently of the closure summary.
type StatusReason string

const (
	// ReasonForemanStartupPending identifies a queued or retrying startup.
	ReasonForemanStartupPending StatusReason = "foreman_startup_pending"
	// ReasonForemanStartupFailed identifies a terminal startup failure.
	ReasonForemanStartupFailed StatusReason = "foreman_startup_failed"
)

// Creation supplies ticket fields before resolving the configured repository.
type Creation struct {
	Title       string
	Description string
	Repository  string
}

// CreateRequest pairs the creation fields with a caller-scoped retry ID.
type CreateRequest struct {
	RequestID RequestID
	Creation
}

// RepositoryBinding is the repository binding frozen into a work item at creation.
type RepositoryBinding struct {
	ID         string
	Name       string
	URL        string
	BaseBranch string
}

// WorkItem holds the state needed to reserve, bind and close an item.
type WorkItem struct {
	ID                 ID
	Team               string
	Title, Description string
	Repository         RepositoryBinding
	Status             Status
	StatusReason       *StatusReason
	Summary            string
	Foreman            Session
}

// Open reports whether the work item still accepts requests.
func (w *WorkItem) Open() bool {
	return w.Status == StatusOpen || w.startupPending()
}

const (
	summaryLimit      = 16 * 1024
	repositoryIDLimit = 128

	// TitleLimit bounds a work-item title in bytes.
	TitleLimit = 16 * 1024
	// DescriptionLimit bounds a work-item description in bytes.
	DescriptionLimit = 1024 * 1024
)

// ValidateCreation checks required request fields and repository ID.
// It does not resolve the repository; invalid creation inputs wrap apperr.ErrInvalid.
func ValidateCreation(s Creation) error {
	if strings.TrimSpace(s.Title) == "" || len(s.Title) > TitleLimit || strings.TrimSpace(s.Description) == "" || len(s.Description) > DescriptionLimit || strings.TrimSpace(s.Repository) == "" || len(s.Repository) > repositoryIDLimit || strings.ContainsAny(s.Repository, "/\\") {
		return fmt.Errorf("title, description, and repository ID are required: %w", apperr.ErrInvalid)
	}
	return nil
}

// ValidateSummary requires nonblank text within the application's byte limit.
// Invalid summaries wrap apperr.ErrInvalid.
func ValidateSummary(s string) error {
	if strings.TrimSpace(s) == "" || len(s) > summaryLimit {
		return fmt.Errorf("summary must be nonblank and at most %d bytes: %w", summaryLimit, apperr.ErrInvalid)
	}
	return nil
}
