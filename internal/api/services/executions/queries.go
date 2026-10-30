package executions

import (
	"context"
	"fmt"

	"github.com/ember-workbench/briquettes/internal/events"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
)

// DefaultPageSize sets the result limit when a read request omits it.
const DefaultPageSize = 100

// MaxPageSize bounds the number of results returned by one read request.
const MaxPageSize = 500

// QueryRepository reads persisted application executions and their collected observations.
type QueryRepository interface {
	Execution(context.Context, string) (executionmodel.Execution, error)
	Executions(context.Context, executionmodel.Filter) (executionmodel.Page, error)
	Detail(context.Context, string) (Detail, error)
}

// StatusReader provides the current execution status for detail presentation.
type StatusReader interface {
	Status(context.Context, string) (executionmodel.Execution, error)
}

// Queries validates read requests and composes execution detail with registered phase metadata.
type Queries struct {
	repository QueryRepository
	registry   *stepcontract.Registry
	status     StatusReader
}

// NewQueries binds persistence, step metadata and an optional current-status reader.
func NewQueries(repository QueryRepository, registry *stepcontract.Registry, status StatusReader) *Queries {
	return &Queries{repository: repository, registry: registry, status: status}
}
func pageLimit(limit int) (int, error) {
	if limit == 0 {
		return DefaultPageSize, nil
	}
	if limit < 1 || limit > MaxPageSize {
		return 0, fmt.Errorf("%w: page limit", events.ErrInvalid)
	}
	return limit, nil
}

// Execution validates the application ID and reads its saved execution.
func (s *Queries) Execution(ctx context.Context, id string) (executionmodel.Execution, error) {
	if !stepcontract.ValidID(id) {
		return executionmodel.Execution{}, fmt.Errorf("%w: invalid execution ID", events.ErrInvalid)
	}
	return s.repository.Execution(ctx, id)
}

// Executions validates pagination and returns matching saved executions.
func (s *Queries) Executions(ctx context.Context, filter executionmodel.Filter) (executionmodel.Page, error) {
	limit, err := pageLimit(filter.Limit)
	if err != nil {
		return executionmodel.Page{}, err
	}
	filter.Limit = limit
	if filter.After < 0 {
		return executionmodel.Page{}, fmt.Errorf("%w: negative cursor", events.ErrInvalid)
	}
	return s.repository.Executions(ctx, filter)
}

// Detail combines retained observations with current status and owner-derived pending operations.
func (s *Queries) Detail(ctx context.Context, id string) (Detail, error) {
	if !stepcontract.ValidID(id) {
		return Detail{}, fmt.Errorf("%w: execution identity", events.ErrInvalid)
	}
	detail, err := s.repository.Detail(ctx, id)
	if err != nil {
		return detail, err
	}
	if s.status != nil {
		if current, err := s.status.Status(ctx, id); err == nil && current.ID != "" {
			detail.Execution = current
		}
	}
	if err := ctx.Err(); err != nil {
		return Detail{}, err
	}
	presentDetail(&detail, s.registry)
	return detail, nil
}
