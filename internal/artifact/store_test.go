package artifact_test

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/ember-workbench/briquettes/internal/artifact"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/implement"
)

func TestArtifactIntegrityAndOwnership(t *testing.T) {
	root := t.TempDir()
	s, err := artifact.New(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	first, err := s.Put(ctx, "job", "text/plain", bytes.NewBufferString("candidate"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Put(ctx, "job", "text/plain", bytes.NewBufferString("candidate"))
	if err != nil {
		t.Fatal(err)
	}
	if first.Digest != second.Digest || first.ID != second.ID {
		t.Fatal("identical content changed identity")
	}
	if _, err := s.Open(ctx, "other", first); err == nil {
		t.Fatal("cross-job artifact read")
	}
	r, err := s.Open(ctx, "job", first)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(r)
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if string(data) != "candidate" {
		t.Fatal(string(data))
	}
	// Store files are immutable to consumers; deliberately tamper as the test's owner.
	if err := os.WriteFile(filepath.Join(root, "job", "objects", first.ID+".data"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open(ctx, "job", first); err == nil {
		t.Fatal("accepted corrupt artifact")
	}
}

func TestReceiptInputIdentityAndPartialWrite(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s, _ := artifact.New(root)
	inv := stepcontract.Invocation{ExecutionID: "job", StepID: "implement", Visit: 1, WorkerID: "coder", WorkerRevision: "1", WorkflowDigest: "workflow"}
	var result implement.Result
	found, err := s.LoadReceipt(ctx, inv, "input", &result)
	if err != nil || found {
		t.Fatal(found, err)
	}
	want := implement.Result{Outcome: "completed", CommitTitle: "fix: example"}
	if err := s.SaveReceipt(ctx, inv, "input", want); err != nil {
		t.Fatal(err)
	}
	found, err = s.LoadReceipt(ctx, inv, "input", &result)
	if err != nil || !found || result.CommitTitle != want.CommitTitle {
		t.Fatal(found, result, err)
	}
	if _, err := s.LoadReceipt(ctx, inv, "different", &result); err == nil {
		t.Fatal("different inputs reused receipt")
	}
	inv.Visit = 2
	dir := filepath.Join(root, "job", "receipts", "implement")
	if err := os.WriteFile(filepath.Join(dir, ".incomplete"), []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	if found, err := s.LoadReceipt(ctx, inv, "input", &result); err != nil || found {
		t.Fatal("partial receipt appeared complete", err)
	}
}
