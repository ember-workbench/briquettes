package history

import (
	"context"
	"fmt"
	"strconv"

	"github.com/ember-workbench/briquettes/internal/execution"
)

type QueryRepository interface {
	Repositories(context.Context, RepositoryFilter) (RepositoryPage, error)
	Run(ctx context.Context, id string) (Run, error)
	Runs(ctx context.Context, filter RunFilter) (RunPage, error)
	History(ctx context.Context, id string) (RunHistory, error)
	Events(ctx context.Context, filter Filter) (EventPage, error)
	Record(ctx context.Context, runID, recordID string) (SourceDetail, error)
}

type Queries struct{ repository QueryRepository }

func NewQueries(repository QueryRepository) *Queries { return &Queries{repository: repository} }

func (s *Queries) Run(ctx context.Context, id string) (Run, error) {
	if !execution.ValidID(id) {
		return Run{}, fmt.Errorf("%w: invalid run ID", ErrInvalid)
	}
	return s.repository.Run(ctx, id)
}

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

func (s *Queries) Runs(ctx context.Context, filter RunFilter) (RunPage, error) {
	limit, err := pageLimit(filter.Limit)
	if err != nil {
		return RunPage{}, err
	}
	filter.Limit = limit
	if filter.After < 0 {
		return RunPage{}, fmt.Errorf("%w: negative cursor", ErrInvalid)
	}
	return s.repository.Runs(ctx, filter)
}

func (s *Queries) History(ctx context.Context, id string) (RunHistory, error) {
	if !execution.ValidID(id) {
		return RunHistory{}, fmt.Errorf("%w: job identity", ErrInvalid)
	}
	return s.repository.History(ctx, id)
}

func (s *Queries) Events(ctx context.Context, filter Filter) (EventPage, error) {
	if !execution.ValidID(filter.RunID) {
		return EventPage{}, fmt.Errorf("%w: job identity", ErrInvalid)
	}
	for _, id := range []string{filter.SessionID, filter.AttemptID} {
		if id != "" && !execution.ValidID(id) {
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
	if _, err := s.repository.Run(ctx, filter.RunID); err != nil {
		return EventPage{}, err
	}
	return s.repository.Events(ctx, filter)
}

func (s *Queries) Record(ctx context.Context, runID, id string) (SourceDetail, error) {
	if !execution.ValidID(runID) || !execution.ValidID(id) {
		return SourceDetail{}, fmt.Errorf("%w: source identity", ErrInvalid)
	}
	return s.repository.Record(ctx, runID, id)
}
