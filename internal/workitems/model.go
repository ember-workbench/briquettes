// Package workitems defines Briquettes's application model, independent of execution providers.
package workitems

import (
	"context"
	"fmt"
	"strings"

	"github.com/ember-workbench/briquettes/internal/apperr"
)

// CompleteRequest supplies a summary for the current conversation's work item.
type CompleteRequest struct {
	Summary string
}

const (
	// StatusOpen identifies a work item still being coordinated.
	StatusOpen = "open"
	// StatusCompleted identifies an item explicitly completed by its foreman.
	StatusCompleted = "completed"
	// StatusCanceled identifies an item whose coordination was canceled.
	StatusCanceled = "canceled"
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
	Status, Summary    string
	Foreman            Session
}

// Open reports whether the work item still accepts requests.
func (w *WorkItem) Open() bool {
	return w.Status == StatusOpen
}

// checkClosure permits an identical retry but never a second outcome.
func (w *WorkItem) checkClosure(ctx context.Context, status, summary string) error {
	if status == StatusCompleted {
		if err := RequireForeman(ctx, w.Foreman); err != nil {
			return err
		}
	} else if status != StatusCanceled {
		return apperr.ErrInvalid
	}
	if w.Open() || (w.Status == status && w.Summary == summary) {
		return nil
	}
	return apperr.ErrInvalid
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
