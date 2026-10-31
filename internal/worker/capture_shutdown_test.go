package worker

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"

	"github.com/ember-workbench/briquettes/internal/capture"
	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
)

type shutdownWorker struct{ start func() error }

func (shutdownWorker) RegisterActivityWithOptions(any, activity.RegisterOptions) {}

func (w shutdownWorker) Start() error { return w.start() }
func (shutdownWorker) Stop()          {} // SDK stop can return before activity cleanup.

func TestWorkerShutdownJoinsActiveCaptureBeforeOutboxClose(t *testing.T) {
	directory := t.TempDir()
	box, err := capture.OpenOutbox(directory, 1048576)
	require.NoError(t, err)
	t.Cleanup(func() { _ = box.Close() })
	factory := capture.NewFactory(box, events.Model{Backend: "mock", SelectionPolicy: "unknown"}, nil)
	lifecycle := newActivityLifecycle()
	entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	activityDone := make(chan error, 1)
	call := guard(definition.WorkerDescriptor{ID: "coder", Revision: "1"}, lifecycle, func(ctx context.Context, input testInput) (string, error) {
		session, err := factory.Begin(ctx, capture.SessionInput{Correlation: events.Correlation{ExecutionID: "job", StepID: "step"}, Directory: t.TempDir(), Prompt: "task", Schema: []byte(`{}`)})
		if err != nil {
			return "", err
		}
		session.Output("stdout", []byte("before shutdown"))
		close(entered)
		<-ctx.Done()
		close(canceled)
		<-release
		session.ProcessExited(nil, ctx.Err())
		session.Finish()
		return "", ctx.Err()
	})
	input := testInput{ExecutionID: "job", StepID: "step", Visit: 1, WorkerID: "coder", WorkerRevision: "1", WorkflowDigest: "snapshot"}
	executor := shutdownWorker{start: func() error {
		go func() { _, err := call(context.Background(), input); activityDone <- err }()
		<-entered
		return nil
	}}
	host := &Host{backend: executor, activities: lifecycle}
	require.NoError(t, host.Start())
	stopped := make(chan error, 1)
	go func() {
		host.Stop()
		stopped <- box.Close()
	}()
	<-entered
	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown did not cancel the active activity")
	}
	select {
	case err := <-stopped:
		t.Fatalf("worker returned before capture finalization: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	_, err = box.Pending(context.Background(), 128, 4194304)
	require.NoError(t, err, "capture dependencies must remain open during cleanup")
	releaseOnce.Do(func() { close(release) })
	require.ErrorIs(t, <-activityDone, context.Canceled)
	require.NoError(t, <-stopped)
	box, err = capture.OpenOutbox(directory, 1048576)
	require.NoError(t, err)
	records, err := box.Pending(context.Background(), 128, 4194304)
	require.NoError(t, err)
	require.Equal(t, "session.finished", records[len(records)-1].Format)
	_, err = call(context.Background(), input)
	require.ErrorIs(t, err, context.Canceled, "shutdown must reject new activity ownership")
}
