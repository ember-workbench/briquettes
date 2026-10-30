package executions

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

type observationEngine struct {
	observed executionmodel.Execution
	err      error
	planID   string
}

func (e *observationEngine) Start(context.Context, executionmodel.SavedExecution) error { return e.err }

func (e *observationEngine) Observe(_ context.Context, id, planID string) (executionmodel.Execution, error) {
	e.planID = planID
	return e.observed, e.err
}

func (e *observationEngine) Cancel(_ context.Context, id, planID string) error {
	e.planID = planID
	return e.err
}

func (e *observationEngine) Health(context.Context) error { return e.err }

func TestStatusKeepsRetainedStateWhenObservationUnavailable(t *testing.T) {
	retained := executionmodel.Execution{ID: "run-1", PlanID: "plan-1", State: "running"}
	engine := &observationEngine{err: errors.New("unavailable")}
	service := &Service{Engine: engine, Queries: recordedRunStub{run: retained}}
	got, err := service.Status(context.Background(), "run-1")
	require.NoError(t, err)
	require.Equal(t, retained, got)
	require.Equal(t, "plan-1", engine.planID)
}

func TestStatusPreservesObservationCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	service := &Service{
		Engine:  &observationEngine{err: context.Canceled},
		Queries: recordedRunStub{run: executionmodel.Execution{ID: "run-1", PlanID: "plan-1"}},
	}
	_, err := service.Status(ctx, "run-1")
	require.ErrorIs(t, err, context.Canceled)
}

func TestStatusUsesLiveObservationScopeWhenAvailable(t *testing.T) {
	for _, tt := range []struct {
		name string
		live string
		want string
	}{
		{name: "current provider run", live: "current-run", want: "current-run"},
		{name: "missing live run", live: "", want: "retained-run"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			retained := executionmodel.Execution{ID: "run-1", PlanID: "plan-1", ObservationScope: "retained-run"}
			service := &Service{
				Engine:  &observationEngine{observed: executionmodel.Execution{ID: "run-1", State: "running", ObservationScope: tt.live}},
				Queries: recordedRunStub{run: retained},
			}
			got, err := service.Status(context.Background(), "run-1")
			require.NoError(t, err)
			require.Equal(t, tt.want, got.ObservationScope)
		})
	}
}
