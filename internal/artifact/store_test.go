package artifact

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/ember-workbench/briquettes/internal/contracts"
)

func TestArtifactIntegrityAndOwnership(t *testing.T) {
	s, err := New(t.TempDir())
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
	r.Close()
	if string(data) != "candidate" {
		t.Fatal(string(data))
	}
	// Store files are immutable to consumers; deliberately tamper as the test's owner.
	if err := os.WriteFile(filepath.Join(s.root, "job", "objects", first.ID+".data"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open(ctx, "job", first); err == nil {
		t.Fatal("accepted corrupt artifact")
	}
}

func TestSnapshotExcludesGitAndRestoresExactFiles(t *testing.T) {
	ctx := context.Background()
	s, _ := New(t.TempDir())
	repo := t.TempDir()
	os.Mkdir(filepath.Join(repo, ".git"), 0700)
	os.WriteFile(filepath.Join(repo, ".git", "secret"), []byte("metadata"), 0600)
	os.WriteFile(filepath.Join(repo, "code.go"), []byte("partial"), 0644)
	ref, err := s.Snapshot(ctx, "job", repo)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "candidate")
	if err := s.Restore(ctx, "job", ref, dest); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dest, "code.go"))
	if err != nil || string(data) != "partial" {
		t.Fatalf("%q %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(dest, ".git")); !os.IsNotExist(err) {
		t.Fatal("git metadata copied")
	}
}

func TestRejectArchiveEscapes(t *testing.T) {
	for _, kind := range []byte{tar.TypeReg, tar.TypeSymlink, tar.TypeLink, tar.TypeChar} {
		t.Run(string(kind), func(t *testing.T) {
			var data bytes.Buffer
			tw := tar.NewWriter(&data)
			h := &tar.Header{Name: "../escape", Typeflag: kind, Mode: 0600, Linkname: "/tmp/outside"}
			if err := tw.WriteHeader(h); err != nil {
				t.Fatal(err)
			}
			tw.Close()
			s, _ := New(t.TempDir())
			ref, err := s.Put(context.Background(), "job", "application/x-tar", &data)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Restore(context.Background(), "job", ref, t.TempDir()); err == nil {
				t.Fatal("unsafe archive accepted")
			}
		})
	}
}

func TestReceiptInputIdentityAndPartialWrite(t *testing.T) {
	ctx := context.Background()
	s, _ := New(t.TempDir())
	inv := contracts.Invocation{JobID: "job", StepID: "implement", Visit: 1, WorkerID: "coder", WorkerRevision: "1", WorkflowDigest: "workflow"}
	var result contracts.ImplementationResult
	found, err := s.LoadReceipt(ctx, inv, "input", &result)
	if err != nil || found {
		t.Fatal(found, err)
	}
	want := contracts.ImplementationResult{Outcome: "completed", CommitMessage: "fix: example"}
	if err := s.SaveReceipt(ctx, inv, "input", want); err != nil {
		t.Fatal(err)
	}
	found, err = s.LoadReceipt(ctx, inv, "input", &result)
	if err != nil || !found || result.CommitMessage != want.CommitMessage {
		t.Fatal(found, result, err)
	}
	if _, err := s.LoadReceipt(ctx, inv, "different", &result); err == nil {
		t.Fatal("different inputs reused receipt")
	}
	inv.Visit = 2
	dir := filepath.Join(s.root, "job", "receipts", "implement")
	os.WriteFile(filepath.Join(dir, ".incomplete"), []byte("partial"), 0600)
	if found, err := s.LoadReceipt(ctx, inv, "input", &result); err != nil || found {
		t.Fatal("partial receipt appeared complete", err)
	}
}
