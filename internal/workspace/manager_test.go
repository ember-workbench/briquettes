package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ember-workbench/briquettes/internal/contracts"
)

func TestWorkspaceRetryPreservesFiles(t *testing.T) {
	manager, err := New(t.TempDir(), "coder")
	if err != nil {
		t.Fatal(err)
	}
	id := contracts.WorkspaceID{JobID: "job", PersonaID: "coder"}
	lease, err := manager.Acquire(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	original := lease.Path()
	if err := os.WriteFile(filepath.Join(original, "partial"), []byte("unfinished change"), 0600); err != nil {
		t.Fatal(err)
	}
	lease.Close()
	lease, err = manager.Acquire(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	data, err := os.ReadFile(filepath.Join(lease.Path(), "partial"))
	if err != nil || lease.Path() != original || string(data) != "unfinished change" {
		t.Fatalf("%q %v", data, err)
	}
	other, err := manager.Acquire(context.Background(), contracts.WorkspaceID{JobID: "other", PersonaID: "coder"})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if other.Path() == original {
		t.Fatal("jobs share workspace")
	}
}

func TestWorkspaceWaitCancellation(t *testing.T) {
	manager, _ := New(t.TempDir(), "coder")
	id := contracts.WorkspaceID{JobID: "job", PersonaID: "coder"}
	first, err := manager.Acquire(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := manager.Acquire(ctx, id); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected exclusive lease, got %v", err)
	}
	first.Close()
	second, err := manager.Acquire(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	second.Close()
}

func TestWorkspaceRejectsOwnerAndPathTraversal(t *testing.T) {
	manager, _ := New(t.TempDir(), "coder")
	for _, id := range []contracts.WorkspaceID{{JobID: "job", PersonaID: "reviewer"}, {JobID: "../outside", PersonaID: "coder"}} {
		if _, err := manager.Acquire(context.Background(), id); err == nil {
			t.Fatal("accepted invalid workspace", id)
		}
	}
}

func TestWorkspaceDoesNotRecreateMissingEstablishedFiles(t *testing.T) {
	manager, _ := New(t.TempDir(), "coder")
	id := contracts.WorkspaceID{JobID: "job", PersonaID: "coder"}
	first, err := manager.Acquire(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	path := first.Path()
	first.Close()
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if lease, err := manager.Acquire(context.Background(), id); err == nil {
		lease.Close()
		t.Fatal("silently recreated lost workspace")
	}
}
