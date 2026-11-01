package codevisit

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestCommitRespectsIgnoreAndPreservesRepositoryConfiguration(t *testing.T) {
	a, _ := fixture(t)
	checkoutCodingRepository(t, a)
	ctx := context.Background()
	lease, err := a.Workspaces.Acquire(ctx, testWorkspace("implement"))
	if err != nil {
		t.Fatal(err)
	}
	root := lease.Path()
	files := map[string]string{".gitignore": ".env\ntracked.log\n.codex/notes.txt\n", "tracked.log": "original", ".codex/config.toml": "tracked settings", ".claude/settings.json": "tracked settings"}
	for name, data := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	testGit(t, root, "add", "--force", ".gitignore", "tracked.log", ".codex/config.toml", ".claude/settings.json")
	testGit(t, root, "commit", "-m", "repository configuration")
	for _, name := range []string{".codex/config.toml", ".claude/settings.json"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("updated settings"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "tracked.log"), []byte("changed tracked file"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("SECRET=local-only"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".codex/notes.txt"), []byte("private local notes"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	result, err := a.Commit(ctx, CommitInput{Invocation: invocation("commit"), Workspace: testWorkspace("commit"), CommitMessage: "fix: source"})
	if err != nil {
		t.Fatal(err)
	}
	if got := testGit(t, root, "ls-tree", "-r", "--name-only", result.Candidate.Commit); strings.Contains(got, ".env") {
		t.Error("ignored local file published")
	}
	if got := testGit(t, root, "show", result.Candidate.Commit+":tracked.log"); got != "changed tracked file" {
		t.Error("tracked ignored file not updated")
	}
	for _, name := range []string{".codex/config.toml", ".claude/settings.json"} {
		cmd := exec.Command("git", "-C", root, "show", result.Candidate.Commit+":"+name)
		if out, err := cmd.CombinedOutput(); err != nil || string(out) != "updated settings" {
			t.Errorf("configuration lost: %s %s %v", name, out, err)
		}
	}
	if data, err := os.ReadFile(filepath.Join(root, ".codex/notes.txt")); err != nil || string(data) != "private local notes" {
		t.Errorf("private files lost: %s %v", data, err)
	}
}

func TestCheckoutAndCommitRelativeSymlinks(t *testing.T) {
	a, remote := fixture(t)
	seed := filepath.Join(filepath.Dir(remote), "seed")
	if err := os.Symlink("code.txt", filepath.Join(seed, "linked.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("missing.txt", filepath.Join(seed, "dangling.txt")); err != nil {
		t.Fatal(err)
	}
	testGit(t, seed, "add", ".")
	testGit(t, seed, "commit", "-m", "relative links")
	testGit(t, seed, "push", remote, "main")
	checkoutCodingRepository(t, a)
	changeWorkspace(t, a)
	result, err := a.Commit(context.Background(), CommitInput{Invocation: invocation("commit"), Workspace: testWorkspace("commit"), CommitMessage: "fix: linked source"})
	if err != nil {
		t.Fatal(err)
	}
	lease, err := a.Workspaces.Acquire(context.Background(), testWorkspace("implement"))
	if err != nil {
		t.Fatal(err)
	}
	defer func(close func() error) { _ = close() }(lease.Close) // Best-effort cleanup.
	for name, target := range map[string]string{"linked.txt": "code.txt", "dangling.txt": "missing.txt"} {
		if got := testGit(t, lease.Path(), "show", result.Candidate.Commit+":"+name); got != target {
			t.Errorf("link %s changed: %s", name, got)
		}
		if got, err := os.Readlink(filepath.Join(lease.Path(), name)); err != nil || got != target {
			t.Errorf("not a link: %s %v", got, err)
		}
	}
}

func TestGitCancellationStopsHelperTree(t *testing.T) {
	root := t.TempDir()
	pidFile := filepath.Join(root, "child.pid")
	binary := filepath.Join(root, "git")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nsleep 300 &\necho $! > '"+pidFile+"'\nwait\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := (&Client{}).git(ctx, root, "fetch"); done <- err }()
	var pid int
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(pidFile); err == nil {
			pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
			if pid > 0 {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if pid == 0 {
		t.Fatal("helper did not start")
	}
	defer func() {
		// Best-effort cleanup; operation errors are handled before returning.
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		_ = syscall.Kill(pid, syscall.SIGKILL) // Best-effort cleanup after an earlier failure.
		processErr := <-done
		t.Fatalf("Git helper survived cancellation and retained the invocation: %v", processErr)
	}
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if syscall.Kill(pid, 0) != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("helper remains alive after Git returned")
}
