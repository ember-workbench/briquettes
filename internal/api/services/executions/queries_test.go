package executions

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

type detailRepository struct {
	QueryRepository
	detail Detail
}

func (r detailRepository) Detail(context.Context, string) (Detail, error) { return r.detail, nil }

type cancelingStatus struct{ cancel context.CancelFunc }

func (s cancelingStatus) Status(context.Context, string) (executionmodel.Execution, error) {
	s.cancel()
	return executionmodel.Execution{}, context.Canceled
}

func TestDetailPreservesCancellationFromLiveStatus(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	queries := NewQueries(detailRepository{detail: Detail{Execution: executionmodel.Execution{ID: "example"}}}, nil, cancelingStatus{cancel: cancel})
	_, err := queries.Detail(ctx, "example")
	require.ErrorIs(t, err, context.Canceled)
}
