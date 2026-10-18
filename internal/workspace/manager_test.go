package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ember-workbench/briquettes/internal/contracts"
)

func TestWorkspaceRetryPreservesFiles(t *testing.T) {
	manager, err := New(t.TempDir(), "coder")
	if err != nil {
		t.Fatal(err)
	}
	id := contracts.WorkspaceID{JobID: "job", OwnerID: "coder", StepID: "implement", Visit: 1}
	lease, err := manager.Acquire(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	original := lease.Path()
	if want := filepath.Join("jobs", "job", "coder", "visits", "1273f0d038d214f1", "workspace"); !strings.HasSuffix(original, want) {
		t.Fatalf("path %s must end in %s", original, want)
	}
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
	other, err := manager.Acquire(context.Background(), contracts.WorkspaceID{JobID: "other", OwnerID: "coder", StepID: "implement", Visit: 1})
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
	id := contracts.WorkspaceID{JobID: "job", OwnerID: "coder", StepID: "implement", Visit: 1}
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
	for _, id := range []contracts.WorkspaceID{{JobID: "job", OwnerID: "reviewer"}, {JobID: "../outside", OwnerID: "coder", StepID: "implement", Visit: 1}} {
		if _, err := manager.Acquire(context.Background(), id); err == nil {
			t.Fatal("accepted invalid workspace", id)
		}
	}
}

func TestWorkspaceDoesNotRecreateMissingEstablishedFiles(t *testing.T) {
	manager, _ := New(t.TempDir(), "coder")
	id := contracts.WorkspaceID{JobID: "job", OwnerID: "coder", StepID: "implement", Visit: 1}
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

func TestDifferentVisitsAreIndependent(t *testing.T) {
	m, _ := New(t.TempDir(), "coder")
	id := contracts.WorkspaceID{JobID: "job", OwnerID: "coder", StepID: "implement", Visit: 1}
	first, err := m.Acquire(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	for _, other := range []contracts.WorkspaceID{{JobID: "job", OwnerID: "coder", StepID: "implement", Visit: 2}, {JobID: "job", OwnerID: "coder", StepID: "other", Visit: 1}} {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		lease, err := m.Acquire(ctx, other)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		if lease.Path() == first.Path() {
			t.Fatal("distinct visits share a workspace")
		}
		lease.Close()
	}
}

func TestWorkspaceRejectsTamperedIdentity(t *testing.T) {
	m, _ := New(t.TempDir(), "coder")
	id := contracts.WorkspaceID{JobID: "job", OwnerID: "coder", StepID: "implement", Visit: 1}
	lease, err := m.Acquire(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(lease.Dir(), "identity.json")
	lease.Close()
	if err := os.WriteFile(marker, []byte(`{"job_id":"job","owner_id":"coder","step_id":"other","visit":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	if lease, err := m.Acquire(context.Background(), id); err == nil {
		lease.Close()
		t.Fatal("accepted identity mismatch")
	}
}

func TestWorkspaceRejectsMissingEstablishedIdentity(t *testing.T) {
	manager, _ := New(t.TempDir(), "coder")
	id := contracts.WorkspaceID{JobID: "job", OwnerID: "coder", StepID: "implement", Visit: 1}
	lease, err := manager.Acquire(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(lease.Dir(), "identity.json")
	partial := filepath.Join(lease.Path(), "partial")
	if err := os.WriteFile(partial, []byte("retained work"), 0600); err != nil {
		t.Fatal(err)
	}
	lease.Close()
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	if retry, err := manager.Acquire(context.Background(), id); err == nil {
		retry.Close()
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
