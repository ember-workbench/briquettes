package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWorkspaceRetryPreservesFiles(t *testing.T) {
	manager, err := New(t.TempDir(), "coder")
	if err != nil {
		t.Fatal(err)
	}
	id := ID{ExecutionID: "job", Group: "coder", Name: "implement"}
	lease, err := manager.Acquire(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	original := lease.Path()
	if want := filepath.Join("executions", "job", "coder", "workspaces", "implement", "workspace"); !strings.HasSuffix(original, want) {
		t.Fatalf("path %s must end in %s", original, want)
	}
	if err := os.WriteFile(filepath.Join(original, "partial"), []byte("unfinished change"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	lease, err = manager.Acquire(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	defer func(close func() error) { _ = close() }(lease.Close) // Best-effort cleanup.
	data, err := os.ReadFile(filepath.Join(lease.Path(), "partial"))
	if err != nil || lease.Path() != original || string(data) != "unfinished change" {
		t.Fatalf("%q %v", data, err)
	}
	other, err := manager.Acquire(context.Background(), ID{ExecutionID: "other", Group: "coder", Name: "implement"})
	if err != nil {
		t.Fatal(err)
	}
	defer func(close func() error) { _ = close() }(other.Close) // Best-effort cleanup.
	if other.Path() == original {
		t.Fatal("jobs share workspace")
	}
}

func TestWorkspaceWaitCancellation(t *testing.T) {
	manager, _ := New(t.TempDir(), "coder")
	id := ID{ExecutionID: "job", Group: "coder", Name: "implement"}
	first, err := manager.Acquire(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := manager.Acquire(ctx, id); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected exclusive lease, got %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := manager.Acquire(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceRejectsOwnerAndPathTraversal(t *testing.T) {
	manager, _ := New(t.TempDir(), "coder")
	for _, id := range []ID{{ExecutionID: "job", Group: "reviewer"}, {ExecutionID: "../outside", Group: "coder", Name: "implement"}} {
		if _, err := manager.Acquire(context.Background(), id); err == nil {
			t.Fatal("accepted invalid workspace", id)
		}
	}
}

func TestWorkspaceDoesNotRecreateMissingEstablishedFiles(t *testing.T) {
	manager, _ := New(t.TempDir(), "coder")
	id := ID{ExecutionID: "job", Group: "coder", Name: "implement"}
	first, err := manager.Acquire(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	path := first.Path()
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if lease, err := manager.Acquire(context.Background(), id); err == nil {
		if err := lease.Close(); err != nil {
			t.Fatal(err)
		}
		t.Fatal("silently recreated lost workspace")
	}
}

func TestDifferentNamesAreIndependent(t *testing.T) {
	m, _ := New(t.TempDir(), "coder")
	id := ID{ExecutionID: "job", Group: "coder", Name: "implement"}
	first, err := m.Acquire(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	defer func(close func() error) { _ = close() }(first.Close) // Best-effort cleanup.
	for _, other := range []ID{{ExecutionID: "job", Group: "coder", Name: "clean"}, {ExecutionID: "job", Group: "coder", Name: "other"}} {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		lease, err := m.Acquire(ctx, other)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		if lease.Path() == first.Path() {
			t.Fatal("distinct visits share a workspace")
		}
		if err := lease.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWorkspaceRejectsTamperedIdentity(t *testing.T) {
	m, _ := New(t.TempDir(), "coder")
	id := ID{ExecutionID: "job", Group: "coder", Name: "implement"}
	lease, err := m.Acquire(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(lease.Dir(), "identity.json")
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, []byte(`{"execution_id":"job","group":"coder","name":"other"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if lease, err := m.Acquire(context.Background(), id); err == nil {
		if err := lease.Close(); err != nil {
			t.Fatal(err)
		}
		t.Fatal("accepted identity mismatch")
	}
}

func TestWorkspaceRejectsMissingEstablishedIdentity(t *testing.T) {
	manager, _ := New(t.TempDir(), "coder")
	id := ID{ExecutionID: "job", Group: "coder", Name: "implement"}
	lease, err := manager.Acquire(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(lease.Dir(), "identity.json")
	partial := filepath.Join(lease.Path(), "partial")
	if err := os.WriteFile(partial, []byte("retained work"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	if retry, err := manager.Acquire(context.Background(), id); err == nil {
		if err := retry.Close(); err != nil {
			t.Fatal(err)
		}
		t.Fatal("recreated missing identity for established workspace")
	}
	data, err := os.ReadFile(partial)
	if err != nil || string(data) != "retained work" {
		t.Fatal("changed established work", string(data), err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("replaced missing identity", err)
	}
}
