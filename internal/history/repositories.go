package history

import (
	"context"
	"fmt"
)

const RepositoryCursorLimit = 4096

type RepositoryFilter struct {
	After string
	Limit int
}
type RepositoryPage struct {
	Items      []string `json:"items"`
	NextCursor string   `json:"next_cursor"`
}

func (s *Queries) Repositories(ctx context.Context, filter RepositoryFilter) (RepositoryPage, error) {
	limit, err := pageLimit(filter.Limit)
	if err != nil {
		return RepositoryPage{}, err
	}
	if len(filter.After) > RepositoryCursorLimit {
		return RepositoryPage{}, fmt.Errorf("%w: repository cursor exceeds limit", ErrInvalid)
	}
	filter.Limit = limit
	return s.repository.Repositories(ctx, filter)
}
