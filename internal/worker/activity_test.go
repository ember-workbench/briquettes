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
