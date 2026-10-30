package events

import (
	"context"
	"fmt"
	"strconv"

	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
)

// QueryRepository reads event pages and original records scoped to an existing execution.
type QueryRepository interface {
	ExecutionExists(context.Context, string) error
	Events(context.Context, Filter) (EventPage, error)
	Record(context.Context, string, string) (SourceDetail, error)
}

// Queries validates feed filters, pagination and original-record lookup identities.
type Queries struct{ repository QueryRepository }

// NewQueries binds event queries to their persistence implementation.
func NewQueries(repository QueryRepository) *Queries { return &Queries{repository: repository} }

// ParseCursor accepts an absent cursor or a nonnegative decimal publication position.
func ParseCursor(value string) (int64, error) {
	if value == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%w: invalid cursor", ErrInvalid)
	}
	return n, nil
}

func pageLimit(limit int) (int, error) {
	if limit == 0 {
		return DefaultPageSize, nil
	}
	if limit < 1 || limit > MaxPageSize {
		return 0, fmt.Errorf("%w: page limit", ErrInvalid)
	}
	return limit, nil
}

// Events validates filters and execution existence before reading the selected event page.
func (s *Queries) Events(ctx context.Context, filter Filter) (EventPage, error) {
	if !stepcontract.ValidID(filter.ExecutionID) {
		return EventPage{}, fmt.Errorf("%w: job identity", ErrInvalid)
	}
	for _, id := range []string{filter.SessionID, filter.AttemptID} {
		if id != "" && !stepcontract.ValidID(id) {
			return EventPage{}, fmt.Errorf("%w: event identity", ErrInvalid)
		}
	}
	limit, err := pageLimit(filter.Limit)
	if err != nil {
		return EventPage{}, err
	}
	filter.Limit = limit
	if filter.After < 0 {
		return EventPage{}, fmt.Errorf("%w: negative cursor", ErrInvalid)
	}
	if err := s.repository.ExecutionExists(ctx, filter.ExecutionID); err != nil {
		return EventPage{}, err
	}
	return s.repository.Events(ctx, filter)
}

// Record validates application/source identities before reading an immutable original.
func (s *Queries) Record(ctx context.Context, executionID, id string) (SourceDetail, error) {
	if !stepcontract.ValidID(executionID) || !stepcontract.ValidID(id) {
		return SourceDetail{}, fmt.Errorf("%w: source identity", ErrInvalid)
	}
	return s.repository.Record(ctx, executionID, id)
}

// Output reads browser-safe agent/worker observations, excluding engine history
// at the repository so filtered pages retain correct publication cursors.
func (s *Queries) Output(ctx context.Context, filter Filter) (EventPage, error) {
	filter.OutputOnly = true
	if filter.Source != "" && !outputSource(filter.Source) {
		return EventPage{}, fmt.Errorf("%w: output source", ErrInvalid)
	}
	page, err := s.Events(ctx, filter)
	if err != nil {
		return page, err
	}
	items := make([]Event, 0, len(page.Items))
	for _, event := range page.Items {
		if outputSource(event.Source) {
			items = append(items, event)
		}
	}
	page.Items = items
	return page, nil
}

func outputSource(source string) bool {
	return source == SourceWorker || source == SourceCodex || source == SourceClaude
}

// OutputRecord prevents original-record inspection from exposing engine history.
func (s *Queries) OutputRecord(ctx context.Context, executionID, id string) (SourceDetail, error) {
	detail, err := s.Record(ctx, executionID, id)
	if err != nil {
		return detail, err
	}
	if !outputSource(detail.Record.Source) {
		return SourceDetail{}, ErrNotFound
	}
	return detail, nil
}
