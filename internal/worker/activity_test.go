package worker

import (
	"context"
	"testing"

	"github.com/ember-workbench/briquettes/internal/workflows/definition"
)

func TestWorkerRejectsWrongInvocation(t *testing.T) {
	descriptor := definition.WorkerDescriptor{ID: "github", Revision: "1"}
	calls := 0
	fn := guard(descriptor, nil, func(context.Context, testInput) (string, error) {
		calls++
		return "pending", nil
	})
	_, err := fn(context.Background(), testInput{ExecutionID: "job", StepID: "checks", Visit: 1, WorkerID: "coder", WorkerRevision: "1"})
	if err == nil || calls != 0 {
		t.Fatal("wrong-worker task executed")
	}
	_, err = fn(context.Background(), testInput{ExecutionID: "job", StepID: "checks", Visit: 1, WorkerID: "github", WorkerRevision: "1", WorkflowDigest: "snapshot"})
	if err != nil || calls != 1 {
		t.Fatal("valid task rejected", err)
	}
}

func TestActivityInitializesRestoredStateBeforeBusinessWork(t *testing.T) {
	lifecycle := newActivityLifecycle()
	defer lifecycle.stop()
	initialized := false
	lifecycle.initialize = func(context.Context) error { initialized = true; return nil }
	descriptor := definition.WorkerDescriptor{ID: "development", Revision: "1"}
	guarded := guard(descriptor, lifecycle, func(context.Context, testInput) (bool, error) { return initialized, nil })
	result, err := guarded(context.Background(), testInput{ExecutionID: "job", StepID: "step", Visit: 1, WorkerID: "development", WorkerRevision: "1", WorkflowDigest: "snapshot"})
	if err != nil || !result {
		t.Fatal("business work started without restored state", err)
	}
}
