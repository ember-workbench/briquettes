package history

import (
	"context"
	"fmt"
	"strconv"

	"github.com/ember-workbench/briquettes/internal/execution"
)

type QueryRepository interface {
	Repositories(context.Context, RepositoryFilter) (RepositoryPage, error)
	Job(ctx context.Context, id string) (Job, error)
	Jobs(ctx context.Context, filter JobFilter) (JobPage, error)
	History(ctx context.Context, id string) (JobHistory, error)
	Events(ctx context.Context, filter Filter) (EventPage, error)
	Record(ctx context.Context, jobID, recordID string) (SourceDetail, error)
}

type Queries struct{ repository QueryRepository }

func NewQueries(repository QueryRepository) *Queries { return &Queries{repository: repository} }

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

func (s *Queries) Jobs(ctx context.Context, filter JobFilter) (JobPage, error) {
	limit, err := pageLimit(filter.Limit)
	if err != nil {
		return JobPage{}, err
	}
	filter.Limit = limit
	if filter.After < 0 {
		return JobPage{}, fmt.Errorf("%w: negative cursor", ErrInvalid)
	}
	return s.repository.Jobs(ctx, filter)
}

func (s *Queries) History(ctx context.Context, id string) (JobHistory, error) {
	if !execution.ValidID(id) {
		return JobHistory{}, fmt.Errorf("%w: job identity", ErrInvalid)
	}
	return s.repository.History(ctx, id)
}

func (s *Queries) Events(ctx context.Context, filter Filter) (EventPage, error) {
	if !execution.ValidID(filter.JobID) {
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
	if _, err := s.repository.Job(ctx, filter.JobID); err != nil {
		return EventPage{}, err
	}
	return s.repository.Events(ctx, filter)
}

func (s *Queries) Record(ctx context.Context, jobID, id string) (SourceDetail, error) {
	if !execution.ValidID(jobID) || !execution.ValidID(id) {
		return SourceDetail{}, fmt.Errorf("%w: source identity", ErrInvalid)
	}
	return s.repository.Record(ctx, jobID, id)
}
