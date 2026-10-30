package worker

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

type testInput struct{ steps.Invocation }
type testBackend struct {
	activities map[string]any
	start      func() error
	stops      int
}

func (b *testBackend) RegisterActivityWithOptions(fn any, options activity.RegisterOptions) {
	if b.activities == nil {
		b.activities = map[string]any{}
	}
	b.activities[options.Name] = fn
}
func (b *testBackend) Start() error {
	if b.start != nil {
		return b.start()
	}
	return nil
}
func (b *testBackend) Stop() { b.stops++ }
func invocation() testInput {
	return testInput{steps.Invocation{ExecutionID: "example", StepID: "measure", Visit: 1, WorkerID: "measurements", WorkerRevision: "1", WorkflowDigest: "snapshot"}}
}
func descriptor() definition.WorkerDescriptor {
	return definition.WorkerDescriptor{ID: "measurements", Revision: "1"}
}

func TestStartFailureRejectsFurtherCalls(t *testing.T) {
	failure := errors.New("polling failed")
	backend := &testBackend{start: func() error { return failure }}
	calls := 0
	host, err := newHost(backend, descriptor(), Activity("MeasureV1", func(context.Context, testInput) (string, error) { calls++; return "measured", nil }))
	require.NoError(t, err)
	require.ErrorIs(t, host.Start(), failure)
	fn := backend.activities["MeasureV1"].(func(context.Context, testInput) (string, error))
	_, err = fn(context.Background(), invocation())
	require.ErrorIs(t, err, context.Canceled)
	require.Zero(t, calls)
	host.Stop()
	host.Stop()
	require.Zero(t, backend.stops)
}
func TestHostJoinsBeforeDependentResourcesClose(t *testing.T) {
	backend := &testBackend{}
	entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	host, err := newHost(backend, descriptor(), Activity("MeasureV1", func(ctx context.Context, _ testInput) (string, error) {
		close(entered)
		<-ctx.Done()
		close(canceled)
		<-release
		return "", ctx.Err()
	}))
	require.NoError(t, err)
	require.NoError(t, host.Start())
	fn := backend.activities["MeasureV1"].(func(context.Context, testInput) (string, error))
	done := make(chan error, 1)
	go func() { _, err := fn(context.Background(), invocation()); done <- err }()
	<-entered
	closed := make(chan struct{})
	go func() { host.Stop(); close(closed) }()
	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("host did not cancel admitted call")
	}
	_, err = fn(context.Background(), invocation())
	require.ErrorIs(t, err, context.Canceled)
	select {
	case <-closed:
		t.Fatal("dependent resources could close before activity cleanup")
	case <-time.After(100 * time.Millisecond):
	}
	releaseOnce.Do(func() { close(release) })
	require.ErrorIs(t, <-done, context.Canceled)
	<-closed
	host.Stop()
	require.Equal(t, 1, backend.stops)
}
func TestDuplicateRegistrationsFailBeforeSDKRegistration(t *testing.T) {
	backend := &testBackend{}
	registration := Activity("MeasureV1", func(context.Context, testInput) (string, error) { return "", nil })
	_, err := newHost(backend, descriptor(), registration, registration)
	require.Error(t, err)
	require.Empty(t, backend.activities)
}

func TestStartFailureJoinsAdmittedCleanup(t *testing.T) {
	backend := &testBackend{}
	entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	failure := errors.New("polling failed after admission")
	host, err := newHost(backend, descriptor(), Activity("MeasureV1", func(ctx context.Context, _ testInput) (string, error) {
		close(entered)
		<-ctx.Done()
		close(canceled)
		<-release
		return "", ctx.Err()
	}))
	require.NoError(t, err)
	fn := backend.activities["MeasureV1"].(func(context.Context, testInput) (string, error))
	activityDone := make(chan error, 1)
	backend.start = func() error {
		go func() { _, err := fn(context.Background(), invocation()); activityDone <- err }()
		<-entered
		return failure
	}
	returned := make(chan error, 1)
	go func() { returned <- host.Start() }()
	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("failed start did not cancel admitted activity")
	}
	select {
	case err := <-returned:
		t.Fatalf("start returned before cleanup: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	releaseOnce.Do(func() { close(release) })
	require.ErrorIs(t, <-activityDone, context.Canceled)
	require.ErrorIs(t, <-returned, failure)
}
