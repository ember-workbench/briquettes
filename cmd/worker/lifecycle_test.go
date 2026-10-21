package main

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/capture"
	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/githubci"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/stretchr/testify/require"
)

type shutdownWorker struct{ start func() error }

func (w shutdownWorker) Start() error { return w.start() }
func (shutdownWorker) Stop()          {} // SDK stop can return before activity cleanup.

func TestWorkerShutdownJoinsActiveCaptureBeforeOutboxClose(t *testing.T) {
	directory := t.TempDir()
	box, err := capture.OpenOutbox(directory, 1048576)
	require.NoError(t, err)
	t.Cleanup(func() { _ = box.Close() })
	store, err := artifact.New(t.TempDir())
	require.NoError(t, err)
	factory := capture.NewFactory(box, store, history.Model{Backend: "mock", SelectionPolicy: "unknown"}, capture.NewMirror(io.Discard, io.Discard))
	lifecycle := newActivityLifecycle()
	entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	activityDone := make(chan error, 1)
	call := guard(definition.WorkerDescriptor{ID: "coder", Revision: "1"}, lifecycle, func(ctx context.Context, input githubci.Input) (githubci.Result, error) {
		session, err := factory.Begin(ctx, capture.SessionInput{Correlation: history.Correlation{JobID: "job", StepID: "step"}, Directory: t.TempDir(), Prompt: "task", Schema: []byte(`{}`)})
		if err != nil {
			return githubci.Result{}, err
		}
		session.Output("stdout", []byte("before shutdown"))
		close(entered)
		<-ctx.Done()
		close(canceled)
		<-release
		session.ProcessExited(nil, ctx.Err())
		session.Finish()
		return githubci.Result{}, ctx.Err()
	})
	input := githubci.Input{Invocation: execution.Invocation{JobID: "job", StepID: "step", Visit: 1, WorkerID: "coder", WorkerRevision: "1", WorkflowDigest: "snapshot"}}
	executor := shutdownWorker{start: func() error {
		go func() { _, err := call(context.Background(), input); activityDone <- err }()
		<-entered
		return nil
	}}
	interrupt := make(chan interface{})
	stopped := make(chan error, 1)
	go func() {
		err := runWorker(executor, lifecycle, interrupt)
		stopped <- errors.Join(err, box.Close())
	}()
	<-entered
	close(interrupt)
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
